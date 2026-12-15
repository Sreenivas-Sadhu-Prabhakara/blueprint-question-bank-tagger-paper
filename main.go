// Command blueprint-question-bank-tagger-paper is a question bank and a paper
// generator for a coaching, vocational or review centre.
//
// Questions are imported and tagged by topic, difficulty and Bloom's level.
// Papers are generated to a blueprint — so many questions on this topic, so
// many hard, so many at this cognitive level — with the options shuffled, an
// answer key derived from the shuffle rather than stored as a letter, and
// questions used on recent papers held back.
//
// Two things in here are not negotiable and are the reason it is worth having.
// First, the answer key is bound to the identity of an option and never to its
// position, so a shuffle moves the printed letter and never the answer. Second,
// a blueprint that cannot be met produces a paper that says, line by line,
// exactly what it is short of and why — it never quietly hands back an
// unbalanced paper, and never quietly reuses a question the no-repeat window
// excluded.
//
// It is one binary with nothing outside the Go standard library. It serves a
// small web interface on the loopback address and stores everything in a plain
// JSON file on the same machine. It makes no outbound network connection of
// any kind: no telemetry, no update check, no account, and no copy of the bank
// anywhere but the file the operator chose.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

//go:embed templates/*.gohtml
var templateFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./blueprint-question-bank-tagger-paper-data.json", "path to the local question bank file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("blueprint-question-bank-tagger-paper: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	server, err := NewServer(store, ui)
	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	httpServer := &http.Server{
		Handler:           server,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("Blueprint question bank and paper generator")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  bank file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")

	if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
