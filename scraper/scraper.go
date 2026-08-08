package scraper

import (
	"errors"
	"fmt"
	"log"
	"math/rand"
	"strings"
	"sync/atomic"
	"time"

	"github.com/playwright-community/playwright-go"
)

// ─── Domain Model ─────────────────────────────────────────────────────────────

type Business struct {
	Name         string
	Phone        string
	Address      string
	Website      string
	InstagramURL string
	City         string
	Niche        string
}

// ─── Selectors ────────────────────────────────────────────────────────────────

const (
	selFeed          = `div[role="feed"]`
	selArticle       = `div[role="feed"] div[role="article"]`
	selFeedAnchors   = `div[role="feed"] a[href*="/maps/place/"]`
	selDetailH1      = `div[role="main"] h1`
	selDetailAddress = `[data-item-id="address"]`
	selDetailPhone   = `[data-item-id^="phone:tel:"]`
	selDetailWebsite = `a[data-item-id="authority"]`
)

const (
	maxScrollAttempts = 40
	feedScrollPause   = 2200 * time.Millisecond
	maxSearchAttempts = 3
	maxDetailAttempts = 3
	timeoutH1         = 12 * time.Second
	timeoutField      = 4 * time.Second
	timeoutNav        = 30 * time.Second
	timeoutFeedWait   = 20 * time.Second
	timeoutNewContext = 12 * time.Second
	timeoutNewPage    = 8 * time.Second
	timeoutClose      = 5 * time.Second
	timeoutEvaluate   = 3 * time.Second
	timeoutWebsiteNav = 15 * time.Second
)

var errDroppedNoInstagram = errors.New("dropped: sem Instagram")

const stealthScript = `
(function () {
	Object.defineProperty(navigator, 'webdriver',  { get: () => undefined });
	Object.defineProperty(navigator, 'plugins',    { get: () => [1, 2, 3, 4, 5] });
	Object.defineProperty(navigator, 'languages',  { get: () => ['pt-BR', 'pt', 'en-US', 'en'] });
	window.chrome = { runtime: {}, loadTimes: () => {}, csi: () => {} };
})();
`

var userAgents = []string{
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/123.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36",
	"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/123.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:124.0) Gecko/20100101 Firefox/124.0",
}

var viewports = []playwright.Size{
	{Width: 1920, Height: 1080},
	{Width: 1366, Height: 768},
	{Width: 1440, Height: 900},
}

func randomUA() string                { return userAgents[rand.Intn(len(userAgents))] }
func randomViewport() playwright.Size { return viewports[rand.Intn(len(viewports))] }
func humanDelay(min, max time.Duration) {
	time.Sleep(min + time.Duration(rand.Int63n(int64(max-min))))
}

type actionTimeoutError struct {
	op    string
	after time.Duration
}

func (e *actionTimeoutError) Error() string {
	return fmt.Sprintf("playwright hard timeout after %s: %s", e.after, e.op)
}

type actionResult[T any] struct {
	value T
	err   error
}

func hardCall[T any](op string, timeout time.Duration, fn func() (T, error)) (T, error) {
	done := make(chan actionResult[T], 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				var zero T
				done <- actionResult[T]{value: zero, err: fmt.Errorf("%s panic: %v", op, r)}
			}
		}()
		value, err := fn()
		done <- actionResult[T]{value: value, err: err}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case result := <-done:
		return result.value, result.err
	case <-timer.C:
		var zero T
		return zero, &actionTimeoutError{op: op, after: timeout}
	}
}

func hardDo(op string, timeout time.Duration, fn func() error) error {
	_, err := hardCall[struct{}](op, timeout, func() (struct{}, error) {
		return struct{}{}, fn()
	})
	return err
}

func IsRecoverablePlaywrightError(err error) bool {
	if err == nil {
		return false
	}

	var timeoutErr *actionTimeoutError
	if errors.As(err, &timeoutErr) {
		return true
	}

	msg := strings.ToLower(err.Error())
	recoverable := []string{
		"target closed",
		"browser has been closed",
		"context or browser has been closed",
		"page, context or browser has been closed",
		"page crashed",
		"browser closed",
		"connection closed",
		"pipe closed",
		"eof",
	}
	for _, needle := range recoverable {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func isBrowserDisconnected(browser playwright.Browser) bool {
	return browser == nil || !browser.IsConnected()
}

type resilientSession struct {
	browser       playwright.Browser
	browserCtx    playwright.BrowserContext
	page          playwright.Page
	pageTimeout   time.Duration
	actionTimeout time.Duration
	poisoned      atomic.Bool
}

func newResilientSession(browser playwright.Browser, pageTimeout time.Duration) *resilientSession {
	if pageTimeout <= 0 {
		pageTimeout = timeoutNav
	}
	return &resilientSession{
		browser:       browser,
		pageTimeout:   pageTimeout,
		actionTimeout: timeoutEvaluate,
	}
}

func (s *resilientSession) open() error {
	if isBrowserDisconnected(s.browser) {
		return fmt.Errorf("browser disconnected")
	}

	vp := randomViewport()
	ctx, err := hardCall("browser.NewContext", timeoutNewContext, func() (playwright.BrowserContext, error) {
		return s.browser.NewContext(playwright.BrowserNewContextOptions{
			UserAgent: playwright.String(randomUA()),
			Viewport:  &vp,
			Locale:    playwright.String("pt-BR"),
		})
	})
	if err != nil {
		return err
	}

	ctx.SetDefaultTimeout(float64(s.pageTimeout / time.Millisecond))
	ctx.SetDefaultNavigationTimeout(float64(timeoutNav / time.Millisecond))
	ctx.OnClose(func(playwright.BrowserContext) {
		s.poisoned.Store(true)
	})
	ctx.OnDialog(func(dialog playwright.Dialog) {
		_ = dialog.Dismiss()
	})
	_ = hardDo("context.AddInitScript", timeoutEvaluate, func() error {
		return ctx.AddInitScript(playwright.Script{Content: playwright.String(stealthScript)})
	})

	page, err := hardCall("context.NewPage", timeoutNewPage, func() (playwright.Page, error) {
		return ctx.NewPage()
	})
	if err != nil {
		_ = closeContext(ctx)
		return err
	}

	page.SetDefaultTimeout(float64(s.pageTimeout / time.Millisecond))
	page.SetDefaultNavigationTimeout(float64(timeoutNav / time.Millisecond))
	page.OnCrash(func(playwright.Page) {
		s.poisoned.Store(true)
	})
	page.OnClose(func(playwright.Page) {
		s.poisoned.Store(true)
	})

	s.browserCtx = ctx
	s.page = page
	s.poisoned.Store(false)
	return nil
}

func (s *resilientSession) ensure() error {
	if s.browserCtx != nil && s.page != nil && !s.poisoned.Load() && !s.page.IsClosed() {
		return nil
	}
	s.close()
	return s.open()
}

func (s *resilientSession) close() {
	if s.browserCtx == nil {
		s.page = nil
		return
	}
	_ = closeContext(s.browserCtx)
	s.browserCtx = nil
	s.page = nil
	s.poisoned.Store(true)
}

func closeContext(ctx playwright.BrowserContext) error {
	return hardDo("context.Close", timeoutClose, func() error {
		return ctx.Close()
	})
}

func (s *resilientSession) poison(err error) {
	if IsRecoverablePlaywrightError(err) {
		s.poisoned.Store(true)
		s.close()
	}
}

func (s *resilientSession) do(op string, timeout time.Duration, fn func(playwright.Page) error) error {
	if err := s.ensure(); err != nil {
		return err
	}
	err := hardDo(op, timeout, func() error {
		if s.page.IsClosed() {
			return fmt.Errorf("target closed: page is already closed")
		}
		return fn(s.page)
	})
	if err != nil {
		s.poison(err)
	}
	return err
}

func sessionCall[T any](s *resilientSession, op string, timeout time.Duration, fn func(playwright.Page) (T, error)) (T, error) {
	if err := s.ensure(); err != nil {
		var zero T
		return zero, err
	}
	value, err := hardCall(op, timeout, func() (T, error) {
		if s.page.IsClosed() {
			var zero T
			return zero, fmt.Errorf("target closed: page is already closed")
		}
		return fn(s.page)
	})
	if err != nil {
		s.poison(err)
	}
	return value, err
}

func (s *resilientSession) gotoURL(targetURL string, timeout time.Duration) error {
	return s.do("page.Goto "+targetURL, timeout+2*time.Second, func(page playwright.Page) error {
		_, err := page.Goto(targetURL, playwright.PageGotoOptions{
			Timeout:   playwright.Float(float64(timeout / time.Millisecond)),
			WaitUntil: playwright.WaitUntilStateDomcontentloaded,
		})
		return err
	})
}

func (s *resilientSession) waitVisible(selector string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		visible, err := sessionCall(s, "visible "+selector, timeoutEvaluate, func(page playwright.Page) (bool, error) {
			value, err := page.Evaluate(`selector => {
				const el = document.querySelector(selector);
				if (!el) return false;
				const style = window.getComputedStyle(el);
				const box = el.getBoundingClientRect();
				return style.visibility !== 'hidden' &&
					style.display !== 'none' &&
					(box.width > 0 || box.height > 0);
			}`, selector)
			if err != nil {
				return false, err
			}
			return boolFromJS(value), nil
		})
		if err != nil {
			if IsRecoverablePlaywrightError(err) {
				return err
			}
			time.Sleep(350 * time.Millisecond)
			continue
		}
		if visible {
			return nil
		}
		time.Sleep(350 * time.Millisecond)
	}
	return fmt.Errorf("%s timeout", selector)
}

func NewBrowserContext(browser playwright.Browser) (playwright.BrowserContext, playwright.Page, error) {
	vp := randomViewport()
	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{
		UserAgent: playwright.String(randomUA()),
		Viewport:  &vp,
		Locale:    playwright.String("pt-BR"),
	})
	if err != nil {
		return nil, nil, err
	}

	page, err := ctx.NewPage()
	if err != nil {
		_ = ctx.Close()
		return nil, nil, err
	}

	_ = page.AddInitScript(playwright.Script{Content: playwright.String(stealthScript)})
	return ctx, page, nil
}

func scrollFeedContainer(session *resilientSession) error {
	prevCount := -1

	for attempt := 0; attempt < maxScrollAttempts; attempt++ {
		count, err := sessionCall(session, "count feed cards", timeoutEvaluate, func(page playwright.Page) (int, error) {
			value, err := page.Evaluate(fmt.Sprintf(`() => document.querySelectorAll(%q).length`, selArticle))
			if err != nil {
				return 0, err
			}
			return intFromJS(value), nil
		})
		if err != nil {
			if IsRecoverablePlaywrightError(err) {
				return err
			}
			time.Sleep(1500 * time.Millisecond)
			continue
		}
		if count > 0 && count == prevCount {
			return nil
		}
		prevCount = count

		scrollDelta := 600 + rand.Intn(300)
		if err := session.do("scroll feed", timeoutEvaluate, func(page playwright.Page) error {
			_, err := page.Evaluate(fmt.Sprintf(`() => {
				const feed = document.querySelector(%q);
				if (!feed) return false;
				feed.scrollBy({ top: %d, behavior: 'smooth' });
				return true;
			}`, selFeed, scrollDelta))
			return err
		}); err != nil && IsRecoverablePlaywrightError(err) {
			return err
		}
		humanDelay(feedScrollPause, feedScrollPause+700*time.Millisecond)
	}
	return nil
}

func extractURLsFromFeed(session *resilientSession) ([]string, error) {
	value, err := sessionCall(session, "extract feed urls", timeoutEvaluate, func(page playwright.Page) (interface{}, error) {
		return page.Evaluate(fmt.Sprintf(`() => Array
			.from(document.querySelectorAll(%q))
			.map(a => a.href || a.getAttribute("href") || "")
			.filter(Boolean)`, selFeedAnchors))
	})
	if err != nil {
		return nil, err
	}

	rawURLs := stringSliceFromJS(value)
	seen := make(map[string]struct{}, len(rawURLs))
	urls := make([]string, 0, len(rawURLs))
	for _, href := range rawURLs {
		if href == "" {
			continue
		}
		if !strings.HasPrefix(href, "http") {
			href = "https://www.google.com" + href
		}
		if _, dup := seen[href]; dup {
			continue
		}
		seen[href] = struct{}{}
		urls = append(urls, href)
	}
	return urls, nil
}

type detailSnapshot struct {
	name      string
	address   string
	phone     string
	website   string
	instagram string
}

func readDetailSnapshot(session *resilientSession) (detailSnapshot, error) {
	value, err := sessionCall(session, "read detail snapshot", timeoutField, func(page playwright.Page) (interface{}, error) {
		return page.Evaluate(fmt.Sprintf(`() => {
			const text = (selector) => {
				const el = document.querySelector(selector);
				return el ? (el.innerText || el.textContent || "").trim() : "";
			};
			const attr = (selector, name) => {
				const el = document.querySelector(selector);
				return el ? (el.getAttribute(name) || "").trim() : "";
			};
			const instagram = Array
				.from(document.querySelectorAll('a[href*="instagram.com"]'))
				.map(a => a.href || a.getAttribute("href") || "")
				.find(Boolean) || "";
			return {
				name: text(%q),
				address: attr(%q, "aria-label"),
				phone: attr(%q, "data-item-id"),
				website: attr(%q, "href"),
				instagram
			};
		}`, selDetailH1, selDetailAddress, selDetailPhone, selDetailWebsite))
	})
	if err != nil {
		return detailSnapshot{}, err
	}

	fields := stringMapFromJS(value)
	return detailSnapshot{
		name:      fields["name"],
		address:   strings.TrimPrefix(fields["address"], "Endereço: "),
		phone:     strings.TrimPrefix(fields["phone"], "phone:tel:"),
		website:   fields["website"],
		instagram: fields["instagram"],
	}, nil
}

func scanWebsiteForInstagram(browser playwright.Browser, website string) (string, error) {
	if website == "" || !strings.HasPrefix(website, "http") {
		return "", nil
	}

	siteSession := newResilientSession(browser, timeoutWebsiteNav)
	defer siteSession.close()

	if err := siteSession.gotoURL(website, timeoutWebsiteNav); err != nil {
		return "", err
	}

	value, err := sessionCall(siteSession, "scan website instagram", timeoutField, func(page playwright.Page) (string, error) {
		raw, err := page.Evaluate(`() => Array
			.from(document.querySelectorAll('a[href*="instagram.com"]'))
			.map(a => a.href || a.getAttribute("href") || "")
			.find(Boolean) || ""`)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(stringFromJS(raw)), nil
	})
	if err != nil {
		return "", err
	}
	return value, nil
}

func navigateAndExtract(session *resilientSession, browser playwright.Browser, detailURL, niche, city string) (Business, error) {
	log.Printf("[Detail] Navigating: %s", detailURL)

	// Jitter Randomizado (2s - 5s) anti-detecção antes de agir na página
	humanDelay(2000*time.Millisecond, 5000*time.Millisecond)

	if err := session.gotoURL(detailURL, timeoutNav); err != nil {
		return Business{}, err
	}

	if err := session.waitVisible(selDetailH1, timeoutH1); err != nil {
		return Business{}, fmt.Errorf("h1 timeout")
	}

	snapshot, err := readDetailSnapshot(session)
	if err != nil {
		return Business{}, err
	}

	// ── Priority 1 & 2: Instagram Hunter ─────────────────────────────────────
	instaURL := snapshot.instagram
	if instaURL == "" && snapshot.website != "" && strings.HasPrefix(snapshot.website, "http") {
		log.Printf("[Scanner] Verificando site oficial para %q", snapshot.name)
		siteInstagram, err := scanWebsiteForInstagram(browser, snapshot.website)
		if err != nil {
			if IsRecoverablePlaywrightError(err) && isBrowserDisconnected(browser) {
				return Business{}, err
			}
			log.Printf("[Scanner] Site ignorado para %q: %v", snapshot.name, err)
		}
		if siteInstagram != "" {
			instaURL = siteInstagram
		}
	}

	// Constraint crucial: descarta se não tiver URL
	if instaURL == "" {
		return Business{}, errDroppedNoInstagram
	}

	return Business{
		Name:         snapshot.name,
		Phone:        snapshot.phone,
		Address:      snapshot.address,
		Website:      snapshot.website,
		InstagramURL: instaURL,
		City:         city,
		Niche:        niche,
	}, nil
}

func ScrapeMapsListing(browser playwright.Browser, searchURL, niche, city string, pageTimeout time.Duration) ([]Business, error) {
	session := newResilientSession(browser, pageTimeout)
	defer session.close()

	var detailURLs []string
	var err error

	for attempt := 1; attempt <= maxSearchAttempts; attempt++ {
		err = session.gotoURL(searchURL, timeoutNav)
		if err == nil {
			err = session.waitVisible(selFeed, timeoutFeedWait)
		}
		if err == nil {
			err = scrollFeedContainer(session)
		}
		if err == nil {
			detailURLs, err = extractURLsFromFeed(session)
		}
		if err == nil && len(detailURLs) > 0 {
			break
		}

		if err == nil {
			err = fmt.Errorf("nenhuma URL extraída")
		}
		if !IsRecoverablePlaywrightError(err) {
			return nil, err
		}
		log.Printf("[Recovery] Search page reset %d/%d after: %v", attempt, maxSearchAttempts, err)
		session.close()
		humanDelay(1500*time.Millisecond, 3500*time.Millisecond)
	}
	if len(detailURLs) == 0 {
		return nil, err
	}

	var businesses []Business
	for idx, detailURL := range detailURLs {
		for attempt := 1; attempt <= maxDetailAttempts; attempt++ {
			b, err := navigateAndExtract(session, browser, detailURL, niche, city)
			if err == nil {
				businesses = append(businesses, b)
				break
			}
			if errors.Is(err, errDroppedNoInstagram) {
				log.Printf("[Skipped] %v", err)
				break
			}
			if !IsRecoverablePlaywrightError(err) {
				log.Printf("[Skipped] %v", err)
				break
			}
			log.Printf("[Recovery] Detail %d/%d reset %d/%d after: %v", idx+1, len(detailURLs), attempt, maxDetailAttempts, err)
			session.close()
			humanDelay(1500*time.Millisecond, 3500*time.Millisecond)
		}
		if isBrowserDisconnected(browser) {
			return businesses, fmt.Errorf("browser disconnected while processing remaining URLs")
		}
	}

	return businesses, nil
}

func boolFromJS(value interface{}) bool {
	b, ok := value.(bool)
	return ok && b
}

func intFromJS(value interface{}) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case float32:
		return int(typed)
	default:
		return 0
	}
}

func stringFromJS(value interface{}) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func stringSliceFromJS(value interface{}) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []interface{}:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			str := stringFromJS(item)
			if str != "" {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}

func stringMapFromJS(value interface{}) map[string]string {
	out := make(map[string]string)
	raw, ok := value.(map[string]interface{})
	if !ok {
		return out
	}
	for key, val := range raw {
		out[key] = stringFromJS(val)
	}
	return out
}
