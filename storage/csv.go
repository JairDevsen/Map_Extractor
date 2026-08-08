// Package storage implements a thread-safe, append-safe CSV writer.
package storage

import (
	"encoding/csv"
	"log"
	"os"
	"sync/atomic"
	"time"

	"b2b-extractor/scraper"
)

// SafeCSVWriter writes Business records to a CSV file.
type SafeCSVWriter struct {
	file          *os.File
	writer        *csv.Writer
	flushInterval time.Duration
	totalWritten  atomic.Int64
}

// NewSafeCSVWriter opens (or creates) the output CSV file in append mode.
func NewSafeCSVWriter(filename string, flushInterval time.Duration) (*SafeCSVWriter, error) {
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}

	w := &SafeCSVWriter{
		file:          file,
		writer:        csv.NewWriter(file),
		flushInterval: flushInterval,
	}

	// Escreve o cabeçalho apenas se o arquivo for novo
	info, err := file.Stat()
	if err == nil && info.Size() == 0 {
		if err := w.writer.Write([]string{
			"Name", "Phone", "Address", "Website", "Instagram", "City", "Niche",
		}); err != nil {
			return nil, err
		}
		w.writer.Flush()
	}

	return w, nil
}

// write appends a single Business record. Called only from Collect().
func (s *SafeCSVWriter) write(b scraper.Business) {
	err := s.writer.Write([]string{
		b.Name,
		b.Phone,
		b.Address,
		b.Website,
		b.InstagramURL,
		b.City,
		b.Niche,
	})
	if err != nil {
		log.Printf("[Storage] Row write error: %v", err)
		return
	}
	s.totalWritten.Add(1)
}

func (s *SafeCSVWriter) flush() {
	s.writer.Flush()
	if err := s.file.Sync(); err != nil {
		log.Printf("[Storage] Sync error: %v", err)
	}
	log.Printf("[Storage] Flushed to disk — %d leads saved so far.", s.totalWritten.Load())
}

func (s *SafeCSVWriter) Close() {
	s.flush()
	if err := s.file.Close(); err != nil {
		log.Printf("[Storage] Close error: %v", err)
	}
	log.Printf("[Storage] File closed. Total leads written: %d", s.totalWritten.Load())
}

func (s *SafeCSVWriter) TotalWritten() int64 {
	return s.totalWritten.Load()
}

// Collect is the single goroutine that owns all writes to the CSV.
func (s *SafeCSVWriter) Collect(results <-chan scraper.Business, done chan<- struct{}) {
	ticker := time.NewTicker(s.flushInterval)
	defer ticker.Stop()

	log.Printf("[Storage] Collector started (flush every %v).", s.flushInterval)

	for {
		select {
		case b, ok := <-results:
			if !ok {
				s.flush()
				log.Printf("[Storage] Collector done. %d total leads.", s.totalWritten.Load())
				close(done)
				return
			}
			s.write(b)

		case <-ticker.C:
			s.flush()
		}
	}
}