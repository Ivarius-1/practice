package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os/exec"
	"sync"
	"time"
)

type CreateReq struct {
	ID  string `json:"id"`
	Cmd string `json:"cmd"`
}

type DeleteReq struct {
	ID string `json:"id"`
}

type ReplicaInfo struct {
	ID      string `json:"id"`
	Port    int    `json:"port"`
	Started string `json:"started"`
	Pid     int    `json:"pid"`
}

var (
	listenAddr string
	controller string
	replicas   = map[string]*exec.Cmd{}
	repInfo    = map[string]ReplicaInfo{}
	mu         sync.Mutex
)

func main() {
	flag.StringVar(&listenAddr, "listen", ":9090", "agent listen addr")
	flag.StringVar(&controller, "controller", "", "controller url")
	flag.Parse()

	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	http.HandleFunc("/create", createHandler)
	http.HandleFunc("/delete", deleteHandler)
	http.HandleFunc("/replicas", replicasHandler)

	go heartbeat()

	log.Printf("agent listening on %s", listenAddr)
	log.Fatal(http.ListenAndServe(listenAddr, nil))
}

func createHandler(w http.ResponseWriter, r *http.Request) {
	var req CreateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", 400)
		return
	}
	cmdStr := req.Cmd
	args := []string{"-c", cmdStr}
	cmd := exec.Command("/bin/sh", args...)
	if err := cmd.Start(); err != nil {
		http.Error(w, fmt.Sprintf("start failed: %v", err), 500)
		return
	}
	pid := cmd.Process.Pid
	started := time.Now().Format(time.RFC3339)
	mu.Lock()
	replicas[req.ID] = cmd
	repInfo[req.ID] = ReplicaInfo{ID: req.ID, Port: 0, Started: started, Pid: pid}
	mu.Unlock()
	w.WriteHeader(201)
	io.WriteString(w, "created")
}

func deleteHandler(w http.ResponseWriter, r *http.Request) {
	var req DeleteReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", 400)
		return
	}
	mu.Lock()
	cmd, ok := replicas[req.ID]
	if ok {
		_ = cmd.Process.Kill()
		delete(replicas, req.ID)
		delete(repInfo, req.ID)
	}
	mu.Unlock()
	w.Write([]byte("deleted"))
}

func replicasHandler(w http.ResponseWriter, r *http.Request) {
	mu.Lock()
	out := map[string]ReplicaInfo{}
	for k, v := range repInfo {
		out[k] = v
	}
	mu.Unlock()
	b, _ := json.MarshalIndent(out, "", "  ")
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

func heartbeat() {
	if controller == "" {
		return
	}
	t := time.NewTicker(5 * time.Second)
	for range t.C {
		url := fmt.Sprintf("%s/agents", controller)
		client := http.Client{Timeout: 2 * time.Second}
		_, _ = client.Get(url)
	}
}