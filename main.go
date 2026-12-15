// Command fabric-bolt-thaan-barcode-remnant-length is a register of the cloth
// on a shop's racks: every bolt (thaan) booked in with its design, its SHADE
// LOT, its width and whatever is known about its length, every cut recorded
// against the bolt it came off, and the remaining length on each roll derived
// by replaying those cuts rather than stored anywhere.
//
// It answers the two questions a cloth counter cannot answer without unrolling
// the stock:
//
//	how many metres are left on this bolt, and how sure are we?
//	can we serve this customer twenty metres WITHOUT a shade step in it?
//
// The second is the one that costs money. Two bolts of the same design from
// different dye lots are not the same cloth, and adding their lengths together
// into one "available" figure is how a customer ends up with a garment that
// has a visible colour step across a seam. This tool never does that.
//
// It is one binary with no dependencies outside the Go standard library — the
// Code 128 encoder behind the bolt labels included. It serves a small web
// interface on the loopback address and stores everything in a plain JSON file
// on the same machine. It makes no outbound network connection of any kind:
// there is no telemetry, no update check and no link to anybody's portal.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"embed"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./fabric-bolt-thaan-barcode-remnant-length-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("fabric-bolt-thaan-barcode-remnant-length: %v", err)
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

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("Fabric bolt (thaan) barcode and remnant-length tracker")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
