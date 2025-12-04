package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"
)

var id string
var port int

func main() {
	flag.StringVar(&id, "id", "payload-unknown", "replica id")
	flag.IntVar(&port, "port", 8081, "port to listen")
	flag.Parse()

	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request){
		w.Write([]byte("ok"))
	})
	http.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request){
		uptime := time.Now().Format(time.RFC3339)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"%s","uptime":"%s"}`, id, uptime)
	})

	addr := fmt.Sprintf(":"+fmt.Sprint(port))
	log.Printf("payload %s listening on %s", id, addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
