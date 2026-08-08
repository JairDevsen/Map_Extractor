package worker

import (
	"fmt"
	"log"
	"net/url"
	"sync"
	"time"

	"b2b-extractor/scraper"
	"github.com/playwright-community/playwright-go"
)

type Job struct {
	City  string
	Niche string
}

const PageTimeout = 12 * time.Minute
const maxJobAttempts = 3

type BrowserFactory func() (playwright.Browser, error)

func Run(id int, browserFactory BrowserFactory, jobs <-chan Job, results chan<- scraper.Business, wg *sync.WaitGroup) {
	defer wg.Done()

	var browser playwright.Browser
	defer func() {
		if browser != nil && browser.IsConnected() {
			_ = browser.Close()
		}
	}()

	var lastCity string

	for job := range jobs {
		// Cooldown de 45s sempre que o Worker transita para uma cidade nova
		if lastCity != "" && lastCity != job.City {
			log.Printf("[Worker %d] Alteração de cidade detectada. Cooldown de 45s...", id)
			time.Sleep(45 * time.Second)
		}
		lastCity = job.City

		searchQuery := fmt.Sprintf("%s em %s", job.Niche, job.City)
		searchURL := "https://www.google.com.br/maps/search/" + url.QueryEscape(searchQuery) + "/"

		log.Printf("[Worker %d] Iniciando extração: %s", id, searchQuery)

		seenLeads := make(map[string]struct{})
		totalSent := 0
		for attempt := 1; attempt <= maxJobAttempts; attempt++ {
			if browser == nil || !browser.IsConnected() {
				var err error
				browser, err = browserFactory()
				if err != nil {
					log.Printf("[Worker %d] Browser launch failed: %v", id, err)
					time.Sleep(10 * time.Second)
					continue
				}
			}

			businesses, err := scraper.ScrapeMapsListing(browser, searchURL, job.Niche, job.City, PageTimeout)
			sent := 0
			for _, b := range businesses {
				key := leadKey(b)
				if _, seen := seenLeads[key]; seen {
					continue
				}
				seenLeads[key] = struct{}{}
				results <- b
				sent++
				totalSent++
			}

			if err == nil {
				log.Printf("[Worker %d] ✓ %d perfis qualificados (com Instagram) em %s", id, totalSent, searchQuery)
				break
			}

			log.Printf("[Worker %d] FAILED %s attempt %d/%d after saving %d partial leads: %v", id, searchQuery, attempt, maxJobAttempts, sent, err)
			if browser != nil && !browser.IsConnected() {
				_ = browser.Close()
				browser = nil
			}
			if attempt == maxJobAttempts {
				break
			}
		}
	}
}

func leadKey(b scraper.Business) string {
	if b.InstagramURL != "" {
		return b.InstagramURL
	}
	return b.Name + "|" + b.Phone + "|" + b.Address
}
