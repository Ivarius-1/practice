package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Replica struct {
	ID      string `json:"id"`
	Node    string `json:"node"`
	Port    int    `json:"port"`
	Started string `json:"started"`
	Healthy bool   `json:"healthy"`
}

type ClusterState struct {
	sync.Mutex
	Replicas map[string]Replica
	Agents   map[string]AgentInfo
	Desired  int
}

type AgentInfo struct {
	Address string `json:"address"`
	Healthy bool   `json:"healthy"`
}

var state = ClusterState{
	Replicas: make(map[string]Replica),
	Agents:   make(map[string]AgentInfo),
	Desired:  0,
}

func main() {
	listen := flag.String("listen", ":8080", "controller listen address")
	agents := flag.String("agents", "", "comma separated agent addresses (host:port)")
	flag.Parse()

	if *agents == "" {
		log.Fatal("provide --agents")
	}

	for _, a := range strings.Split(*agents, ",") {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		state.Agents[a] = AgentInfo{Address: a, Healthy: true}
	}

	http.HandleFunc("/status", statusHandler)
	http.HandleFunc("/scale", scaleHandler)
	http.HandleFunc("/agents", agentsHandler)

	go reconcileLoop()

	log.Printf("controller listening on %s", *listen)
	log.Fatal(http.ListenAndServe(*listen, nil))
}

func statusHandler(w http.ResponseWriter, r *http.Request) {
	state.Lock()
	defer state.Unlock()
	out := map[string]interface{}{
		"desired":  state.Desired,
		"replicas": state.Replicas,
		"agents":   state.Agents,
		"time":     time.Now().Format(time.RFC3339),
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

type scaleReq struct {
	Service  string `json:"service"`
	Replicas int    `json:"replicas"`
}

func scaleHandler(w http.ResponseWriter, r *http.Request) {
	var req scaleReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", 400)
		return
	}
	state.Lock()
	state.Desired = req.Replicas
	state.Unlock()
	w.WriteHeader(202)
	w.Write([]byte("accepted"))
}

func agentsHandler(w http.ResponseWriter, r *http.Request) {
	state.Lock()
	defer state.Unlock()
	b, _ := json.MarshalIndent(state.Agents, "", "  ")
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

func reconcileLoop() {
	ticker := time.NewTicker(3 * time.Second)
	for range ticker.C {
		state.Lock()
		desired := state.Desired
		current := len(state.Replicas)
		agents := make([]string, 0, len(state.Agents))
		for a := range state.Agents {
			agents = append(agents, a)
		}
		state.Unlock()

		if len(agents) == 0 {
			log.Println("reconcile: no agents available")
			continue
		}

		if desired > current {
			need := desired - current
			for i := 0; i < need; i++ {
				target := agents[(current+i)%len(agents)]
				go createReplicaOnAgent(target)
			}
		} else if desired < current {
			toRemove := current - desired
			state.Lock()
			ids := make([]string, 0, len(state.Replicas))
			for id := range state.Replicas {
				ids = append(ids, id)
			}
			state.Unlock()
			for i := 0; i < toRemove && i < len(ids); i++ {
				id := ids[i]
				go deleteReplica(id)
			}
		}

		healthCheck()
	}
}

func createReplicaOnAgent(agentAddr string) {
	id := fmt.Sprintf("replica-%d", time.Now().UnixNano()/1e6)
	req := map[string]interface{}{
		"id":  id,
		"cmd": "./payload --id=" + id + " --port=0", 
	}
	b, _ := json.Marshal(req)
	url := fmt.Sprintf("http://%s/create", agentAddr)
	resp, err := http.Post(url, "application/json", strings.NewReader(string(b)))
	if err != nil {
		log.Printf("createReplicaOnAgent: POST to %s failed: %v", url, err)
		return
	}
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	log.Printf("createReplicaOnAgent: requested %s on %s", id, agentAddr)
}

func deleteReplica(id string) {
	state.Lock()
	rep, ok := state.Replicas[id]
	state.Unlock()
	if !ok {
		log.Printf("deleteReplica: replica %s not found in state", id)
		return
	}
	url := fmt.Sprintf("http://%s/delete", rep.Node)
	req := map[string]string{"id": id}
	b, _ := json.Marshal(req)
	resp, err := http.Post(url, "application/json", strings.NewReader(string(b)))
	if err != nil {
		log.Printf("deleteReplica: POST to %s failed: %v", url, err)
		return
	}
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	log.Printf("deleteReplica: requested delete %s on %s", id, rep.Node)
}

func healthCheck() {
	state.Lock()
	agents := make(map[string]AgentInfo)
	for k, v := range state.Agents {
		agents[k] = v
	}
	state.Unlock()

	for addr := range agents {
		ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)

		req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://%s/healthz", addr), nil)
		if err != nil {
			log.Printf("healthCheck: create request failed for %s: %v", addr, err)
			cancel()
			continue
		}

		resp, err := http.DefaultClient.Do(req)
		cancel()

		state.Lock()
		info := state.Agents[addr]
		if err != nil {
			info.Healthy = false
			state.Agents[addr] = info
			state.Unlock()
			log.Printf("healthCheck: ping %s failed: %v", addr, err)
			continue
		}
		if resp == nil {
			info.Healthy = false
			state.Agents[addr] = info
			state.Unlock()
			log.Printf("healthCheck: nil response from %s", addr)
			continue
		}

		if resp.StatusCode != 200 {
			info.Healthy = false
		} else {
			info.Healthy = true
		}
		state.Agents[addr] = info
		state.Unlock()

		if resp.Body != nil {
			resp.Body.Close()
		}
	}

	for addr := range agents {
		resp, err := http.Get(fmt.Sprintf("http://%s/replicas", addr))
		if err != nil {
			continue
		}
		if resp == nil || resp.Body == nil {
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			continue
		}
		var listing map[string]Replica
		if json.NewDecoder(resp.Body).Decode(&listing) == nil {
			state.Lock()
			for id, r := range listing {
				r.Node = addr
				state.Replicas[id] = r
			}
			for id, r := range state.Replicas {
				if r.Node == addr {
					if _, ok := listing[id]; !ok {
						delete(state.Replicas, id)
					}
				}
			}
			state.Unlock()
		}
		resp.Body.Close()
	}
}
