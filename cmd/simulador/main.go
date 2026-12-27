// Comando simulador: serviços externos falsos para desenvolver o aplicativo sem
// acessar Google Maps, Instagram ou OpenStreetMap. Veja o README.
package main

import (
	"flag"
	"log"
	"net/http"

	"b2b-extractor/internal/simulator"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8099", "endereço de escuta")
	flag.Parse()
	log.Printf("simulador em http://%s (use MAP_EXTRACTOR_MAPS_URL=http://%s/maps)", *addr, *addr)
	log.Fatal(http.ListenAndServe(*addr, simulator.New()))
}
