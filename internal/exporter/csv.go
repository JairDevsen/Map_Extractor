package exporter

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/textnorm"
)

// ReadCSV lê uma planilha de leads, incluindo as geradas pelas versões de linha
// de comando (leads_brasil.csv e leads_premium.csv). As colunas são
// reconhecidas pelo cabeçalho, em português ou inglês.
func ReadCSV(path string) ([]domain.Lead, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	in := bufio.NewReader(f)
	if bom, err := in.Peek(3); err == nil && string(bom) == "\ufeff" {
		in.Discard(3)
	}
	first, err := in.Peek(4096)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return nil, err
	}
	line, _, _ := strings.Cut(string(first), "\n")
	r := csv.NewReader(in)
	r.FieldsPerRecord = -1
	if strings.Count(line, ";") > strings.Count(line, ",") {
		r.Comma = ';'
	}
	header, err := r.Read()
	if err != nil {
		return nil, errors.New("o arquivo está vazio ou não é um CSV")
	}

	index := map[string]int{}
	for i, h := range header {
		for _, c := range Columns {
			if f := textnorm.Fold(h); f == textnorm.Fold(c.Header) || f == textnorm.Fold(c.Label) || f == textnorm.Fold(c.Key) {
				if _, dup := index[c.Key]; !dup {
					index[c.Key] = i
				}
			}
		}
	}
	if _, ok := index["name"]; !ok {
		return nil, errors.New("o CSV precisa de uma coluna Name ou Nome da empresa")
	}

	var leads []domain.Lead
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return leads, nil
		}
		if err != nil {
			return nil, fmt.Errorf("CSV inválido: %w", err)
		}
		get := func(key string) string {
			if i, ok := index[key]; ok && i < len(rec) {
				return strings.TrimSpace(strings.TrimPrefix(rec[i], "'"))
			}
			return ""
		}
		l := domain.Lead{Name: get("name"), Phone: get("phone"), Address: get("address"), Website: get("website"),
			Instagram: get("instagram"), Niche: get("niche"), Category: get("category"), Notes: get("notes"),
			Region: get("region"), Followers: -1}
		if l.Name == "" {
			continue
		}
		city, state, _ := strings.Cut(get("city"), ",")
		l.City, l.State = strings.TrimSpace(city), strings.TrimSpace(state)
		if n, err := strconv.Atoi(get("followers")); err == nil && n >= 0 {
			l.Followers, l.InstaChecked = n, domain.NowMs()
		}
		leads = append(leads, l)
	}
}
