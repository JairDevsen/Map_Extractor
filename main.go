package main

import (
	"log"
	"math/rand"
	"sync"
	"time"

	"b2b-extractor/scraper"
	"b2b-extractor/storage"
	"b2b-extractor/worker"

	"github.com/playwright-community/playwright-go"
)

const (
	NumWorkers    = 1 // Mantido em 1 para poupar processamento local
	OutputFile    = "leads_brasil.csv"
	FlushInterval = 15 * time.Second
)

func main() {
	rand.Seed(time.Now().UnixNano())
	log.Println("[Main] Engine B2B Nacional starting...")

	err := playwright.Install()
	pw, err := playwright.Run()
	if err != nil {
		log.Fatalf("could not start playwright: %v", err)
	}
	defer pw.Stop()

	// Configuração global para depuração visual

	launchBrowser := func() (playwright.Browser, error) {
		return pw.Chromium.Launch(playwright.BrowserTypeLaunchOptions{
			Headless:       playwright.Bool(false),
			ExecutablePath: playwright.String("/usr/bin/chromium-browser"),
			Args: []string{
				"--disable-dev-shm-usage",
				"--disable-gpu",
				"--disable-backgrounding-occluded-windows",
				"--disable-renderer-backgrounding",
				"--disable-background-timer-throttling",
				"--no-first-run",
				"--no-default-browser-check",
			},
		})
	}

	niches := []string{
		"Dentista", "Cardiologista", "Advogado", "Escritório de advocacia",
		"Material de construção", "Fonoaudiólogo", "Oftalmologista",
		"Clínica de estética", "Clínica de HOF",
	}

	cities := []string{
		"São Paulo, SP", "Rio de Janeiro, RJ", "Belo Horizonte, MG", "Brasília, DF",
		"Salvador, BA", "Fortaleza, CE", "Recife, PE", "Curitiba, PR",
		"Porto Alegre, RS", "Goiânia, GO", "Belém, PA", "Manaus, AM",
		"Campinas, SP", "São Luís, MA", "Maceió, AL", "Natal, RN",
		"João Pessoa, PB", "Teresina, PI", "Aracaju, SE", "Cuiabá, MT",
		"Campo Grande, MS", "Vitória, ES",
	}

	// Embaralha as cidades e os nichos para evitar padrões previsíveis
	rand.Shuffle(len(cities), func(i, j int) { cities[i], cities[j] = cities[j], cities[i] })

	var allJobs []worker.Job
	for _, city := range cities {
		rand.Shuffle(len(niches), func(i, j int) { niches[i], niches[j] = niches[j], niches[i] })
		for _, niche := range niches {
			allJobs = append(allJobs, worker.Job{
				City:  city,
				Niche: niche,
			})
		}
	}

	csvWriter, err := storage.NewSafeCSVWriter(OutputFile, FlushInterval)
	if err != nil {
		log.Fatalf("[Main] Failed to open CSV: %v", err)
	}
	defer csvWriter.Close()

	jobs := make(chan worker.Job, len(allJobs))
	results := make(chan scraper.Business, 100)
	collectorDone := make(chan struct{})

	go csvWriter.Collect(results, collectorDone)

	var wg sync.WaitGroup
	for i := 1; i <= NumWorkers; i++ {
		wg.Add(1)
		go worker.Run(i, launchBrowser, jobs, results, &wg)
	}

	for _, job := range allJobs {
		jobs <- job
	}
	close(jobs)

	wg.Wait()
	close(results)
	<-collectorDone
	log.Println("[Main] Operação Nacional Concluída.")
}
