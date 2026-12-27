package exporter

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"b2b-extractor/internal/domain"

	"github.com/xuri/excelize/v2"
)

// Options define o formato de um arquivo exportado.
type Options struct {
	Format    string // csv, xlsx, json
	Columns   []string
	Delimiter string // somente CSV
	BOM       bool   // somente CSV: ajuda o Excel a reconhecer acentos
}

// Source percorre os leads, chamando a função para cada um.
type Source func(func(domain.Lead) error) error

type sink interface {
	write([]any) error
	finish() error
}

// Write exporta os leads e devolve a quantidade de linhas. O conteúdo vai
// primeiro para um arquivo temporário na mesma pasta e só substitui o destino
// quando está completo, para nunca deixar uma planilha pela metade.
func Write(path string, opts Options, src Source) (rows int, err error) {
	cols, err := pick(opts.Columns)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, fmt.Errorf("não foi possível usar a pasta de destino: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".exportando-*")
	if err != nil {
		return 0, fmt.Errorf("sem permissão para gravar na pasta de destino: %w", err)
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	out, err := newSink(tmp, opts, cols)
	if err != nil {
		return 0, err
	}
	err = src(func(l domain.Lead) error {
		row := make([]any, len(cols))
		for i, c := range cols {
			row[i] = c.value(l)
		}
		rows++
		return out.write(row)
	})
	if err != nil {
		return 0, err
	}
	if err = out.finish(); err != nil {
		return 0, err
	}
	if err = tmp.Sync(); err != nil {
		return 0, err
	}
	if err = tmp.Close(); err != nil {
		return 0, err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return 0, fmt.Errorf("não foi possível gravar %s; feche o arquivo se ele estiver aberto: %w", filepath.Base(path), err)
	}
	return rows, nil
}

func newSink(w io.Writer, opts Options, cols []Column) (sink, error) {
	header := make([]any, len(cols))
	for i, c := range cols {
		header[i] = c.Header
	}
	switch opts.Format {
	case "csv":
		return newCSV(w, opts, header)
	case "xlsx":
		return newXLSX(w, header)
	case "json":
		s := &jsonSink{w: bufio.NewWriter(w), cols: cols}
		_, err := s.w.WriteString("[")
		return s, err
	}
	return nil, fmt.Errorf("formato desconhecido: %q", opts.Format)
}

type csvSink struct{ w *csv.Writer }

func newCSV(w io.Writer, opts Options, header []any) (sink, error) {
	if opts.BOM {
		if _, err := io.WriteString(w, "\ufeff"); err != nil {
			return nil, err
		}
	}
	s := &csvSink{csv.NewWriter(w)}
	if opts.Delimiter == ";" {
		s.w.Comma = ';'
	}
	return s, s.write(header)
}

func (s *csvSink) write(row []any) error {
	rec := make([]string, len(row))
	for i, v := range row {
		if str, ok := v.(string); ok {
			rec[i] = safeCell(str)
		} else {
			rec[i] = text(v)
		}
	}
	return s.w.Write(rec)
}

func (s *csvSink) finish() error {
	s.w.Flush()
	return s.w.Error()
}

type xlsxSink struct {
	out  io.Writer
	file *excelize.File
	sw   *excelize.StreamWriter
	row  int
	cols int
}

const sheet = "Leads"

func newXLSX(w io.Writer, header []any) (sink, error) {
	f := excelize.NewFile()
	s := &xlsxSink{out: w, file: f, cols: len(header)}
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	if s.sw, err = f.NewStreamWriter(sheet); err != nil {
		return nil, err
	}
	if err := s.sw.SetColWidth(1, len(header), 24); err != nil {
		return nil, err
	}
	if err := s.sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return nil, err
	}
	cells := make([]any, len(header))
	for i, h := range header {
		cells[i] = excelize.Cell{StyleID: bold, Value: h}
	}
	return s, s.write(cells)
}

func (s *xlsxSink) write(row []any) error {
	s.row++
	return s.sw.SetRow(fmt.Sprintf("A%d", s.row), row)
}

func (s *xlsxSink) finish() error {
	defer s.file.Close()
	if err := s.sw.Flush(); err != nil {
		return err
	}
	last, err := excelize.CoordinatesToCellName(s.cols, max(s.row, 2))
	if err != nil {
		return err
	}
	if err := s.file.AutoFilter(sheet, "A1:"+last, nil); err != nil {
		return err
	}
	return s.file.Write(s.out)
}

type jsonSink struct {
	w    *bufio.Writer
	cols []Column
	n    int
}

func (s *jsonSink) write(row []any) error {
	sep := "\n  {"
	if s.n > 0 {
		sep = ",\n  {"
	}
	s.n++
	if _, err := s.w.WriteString(sep); err != nil {
		return err
	}
	for i, v := range row {
		if v == "" {
			v = nil // ausência de dado é null, não texto vazio
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if i > 0 {
			s.w.WriteString(", ")
		}
		fmt.Fprintf(s.w, "%q: %s", s.cols[i].Key, raw)
	}
	_, err := s.w.WriteString("}")
	return err
}

func (s *jsonSink) finish() error {
	s.w.WriteString("\n]\n")
	return s.w.Flush() // bufio guarda e devolve aqui o primeiro erro de escrita
}

// FileName monta um nome de arquivo válido em qualquer sistema.
func FileName(base, format string) string {
	base = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			return '-'
		}
		return r
	}, strings.TrimSpace(base))
	if base = strings.Trim(base, ". "); base == "" {
		base = "leads"
	}
	if r := []rune(base); len(r) > 80 {
		base = string(r[:80])
	}
	return base + "." + format
}
