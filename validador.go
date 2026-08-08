package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/playwright-community/playwright-go"
)

// ─── CONFIGURAÇÕES ────────────────────────────────────────────────────────────
const (
	InputFile    = "leads_brasil.csv"
	OutputFile   = "leads_premium.csv"
	MinFollowers = 10000 // Filtro de corte
	CooldownSeg  = 5     // Pausa entre perfis para não acionar o bloqueio
)

var followRegex = regexp.MustCompile(`(?i)([\d\.,]+)\s*([KMB]?)\s*(?:Followers|Seguidores)`)

func main() {
	log.Println("[Validador] Iniciando refinaria de leads com motor Playwright...")

	// 1. INICIA O MOTOR PLAYWRIGHT
	err := playwright.Install()
	pw, err := playwright.Run()
	if err != nil {
		log.Fatalf("Erro ao iniciar playwright: %v", err)
	}
	defer pw.Stop()

	// Usamos Headless = false devido ao Wayland no Fedora (evita deadlock)
	browser, err := pw.Chromium.Launch(playwright.BrowserTypeLaunchOptions{
		Headless:       playwright.Bool(false),
		ExecutablePath: playwright.String("/usr/bin/chromium-browser"),
	})
	if err != nil {
		log.Fatalf("Erro ao lançar browser: %v", err)
	}
	defer browser.Close()

	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{
		Locale: playwright.String("pt-BR"),
	})
	if err != nil {
		log.Fatalf("Erro no contexto: %v", err)
	}
	defer ctx.Close()

	page, err := ctx.NewPage() // A NOSSA ABA ÚNICA DA REFINARIA
	if err != nil {
		log.Fatalf("Erro na página: %v", err)
	}

	// 2. PREPARA OS ARQUIVOS CSV
	inFile, err := os.Open(InputFile)
	if err != nil {
		log.Fatalf("Erro ao abrir CSV original: %v", err)
	}
	defer inFile.Close()

	outFile, err := os.Create(OutputFile)
	if err != nil {
		log.Fatalf("Erro ao criar CSV final: %v", err)
	}
	defer outFile.Close()

	reader := csv.NewReader(inFile)
	writer := csv.NewWriter(outFile)
	defer writer.Flush()

	header, err := reader.Read()
	if err != nil {
		log.Fatalf("Erro ao ler cabeçalho: %v", err)
	}
	
	// Encontra a coluna do Instagram dinamicamente e adiciona a coluna "Seguidores"
	instaIdx := -1
	for i, col := range header {
		if strings.Contains(strings.ToLower(col), "instagram") {
			instaIdx = i
			break
		}
	}
	if instaIdx == -1 {
		instaIdx = 4 // Fallback para a nossa estrutura padrão
	}

	header = append(header, "Seguidores")
	writer.Write(header)

	totalAnalisados := 0
	totalAprovados := 0

	// 3. O LOOP DE EXTRAÇÃO
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(record) <= instaIdx {
			continue
		}

		instaURL := record[instaIdx]
		if instaURL == "" || !strings.Contains(instaURL, "instagram.com") {
			continue
		}

		totalAnalisados++
		log.Printf("[Analisando %d] %s", totalAnalisados, instaURL)

		// O Motor vai até a página
		_, err = page.Goto(instaURL, playwright.PageGotoOptions{
			Timeout:   playwright.Float(20000),
			WaitUntil: playwright.WaitUntilStateDomcontentloaded,
		})
		
		if err != nil {
			log.Printf("  └─ ❌ Ignorado (Timeout na página)")
			continue
		}

		// Tenta extrair a tag meta direto do DOM renderizado
		content, err := page.Locator(`meta[property="og:description"]`).First().GetAttribute("content", playwright.LocatorGetAttributeOptions{
			Timeout: playwright.Float(3000),
		})

		if err != nil || content == "" {
			log.Printf("  └─ ❌ Ignorado (Login Wall bloqueou a visualização)")
			time.Sleep(time.Duration(CooldownSeg) * time.Second)
			continue
		}

		seguidores, err := parseFollowers(content)
		if err != nil {
			log.Printf("  └─ ❌ Ignorado (Não achou texto de seguidores)")
		} else if seguidores >= MinFollowers {
			log.Printf("  └─ ✓ APROVADO: %d seguidores", seguidores)
			record = append(record, fmt.Sprintf("%d", seguidores))
			writer.Write(record)
			writer.Flush()
			totalAprovados++
		} else {
			log.Printf("  └─ ❌ Descartado: %d seguidores", seguidores)
		}

		time.Sleep(time.Duration(CooldownSeg) * time.Second)
	}

	log.Printf("\n[Refinaria Concluída] %d analisados | %d PREMIUM salvos em %s", totalAnalisados, totalAprovados, OutputFile)
}

func parseFollowers(content string) (int, error) {
	followMatch := followRegex.FindStringSubmatch(content)
	if len(followMatch) < 3 {
		return 0, fmt.Errorf("padrão de seguidores não encontrado")
	}

	// 1. Pega o número cru capturado pela Regex (ex: "12,5", "3.541", "100")
	rawNumber := followMatch[1]
	
	// 2. Verifica se existe o sufixo multiplicador K ou M
	multiplierStr := strings.ToUpper(followMatch[2])

	var baseNum float64
	var err error

	if multiplierStr == "K" || multiplierStr == "M" {
		// Se tem K ou M, o ponto/vírgula significa decimal (ex: 12.5K = 12500)
		numStr := strings.ReplaceAll(rawNumber, ",", ".")
		baseNum, err = strconv.ParseFloat(numStr, 64)
		if err != nil {
			return 0, err
		}
		if multiplierStr == "K" {
			baseNum *= 1000
		} else if multiplierStr == "M" {
			baseNum *= 1000000
		}
	} else {
		// Se NÃO tem K ou M, o ponto/vírgula é só formatação de milhar (ex: 3.541 = 3541)
		// Portanto, nós apagamos os pontos e vírgulas antes de converter.
		cleanNum := strings.ReplaceAll(rawNumber, ".", "")
		cleanNum = strings.ReplaceAll(cleanNum, ",", "")
		
		baseNum, err = strconv.ParseFloat(cleanNum, 64)
		if err != nil {
			return 0, err
		}
	}

	return int(baseNum), nil
}