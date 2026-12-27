package store

import (
	"database/sql"
	"errors"
	"io"
	"net/url"
)

// ErrLocked indica que outra janela do aplicativo já usa os mesmos dados.
var ErrLocked = errors.New("o Map Extractor já está aberto")

// Lock impede dois processos sobre os mesmos dados. A trava é do SQLite, então
// o sistema operacional a libera mesmo se o aplicativo for encerrado à força.
func Lock(path string) (io.Closer, error) {
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?_pragma=busy_timeout(200)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("BEGIN EXCLUSIVE"); err != nil {
		db.Close()
		return nil, ErrLocked
	}
	return db, nil
}
