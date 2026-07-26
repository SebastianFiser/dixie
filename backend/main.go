package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type ServerStatus string

const (
	StatusRunning  ServerStatus = "running"
	StatusStopped  ServerStatus = "stopped"
	StatusError    ServerStatus = "error"
	StatusStarting ServerStatus = "starting"
)

type ServerConfig struct {
	Name    string
	Loader  string
	Version string
	Port    int
}

type ServerStats struct {
	CPUUsage    float64
	MemoryUsage float64
}

type Server struct {
	ID          string
	Config      ServerConfig
	Status      ServerStatus
	ContainerID string
	Stats       *ServerStats
}

var placeholderUsername = struct {
	Username     string
	PasswordHash string
}{
	Username:     "admin",
	PasswordHash: "$2a$10$JVkuo1tjrs4QDZZNTzkrVOgSffrajWyH6zgazaRq1elyWufq/dc1O",
}

var sessions = make(map[string]string)

var (
	servers      = make(map[string]Server)
	serversMutex sync.RWMutex
)

func generateToken() (string, error) {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return "", err
	}
	return hex.EncodeToString(token), nil
}

func healthHandler(w http.ResponseWriter, r *http.Request) {

	w.Header().Set("Content-Type", "application/json")
	response := map[string]string{"status": "ok"}

	json.NewEncoder(w).Encode(response)
}

func loginHandler(w http.ResponseWriter, r *http.Request) {

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var credentials struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	if err := json.NewDecoder(r.Body).Decode(&credentials); err != nil {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `<div id="status" class="error">Bad request: %v</div>`, err)
		return
	}

	if credentials.Username == "" || credentials.Password == "" {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `<div id="status" class="error">Username and password are required</div>`)
		return
	}

	if credentials.Username != placeholderUsername.Username {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintf(w, `<div id="status" class="error">Invalid Credentials</div>`)
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(placeholderUsername.PasswordHash), []byte(credentials.Password)); err != nil {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintf(w, `<div id="status" class="error">Invalid Credentials</div>`)
		return
	}

	token, err := generateToken()
	if err != nil {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprintf(w, `<div id="status" class="error">Internal server error</div>`)
		return
	}
	sessions[token] = credentials.Username

	http.SetCookie(w, &http.Cookie{
		Name:     "session_token",
		Value:    token,
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteStrictMode,
		Path:     "/",
	})

	w.Header().Set("HX-Redirect", "/dashboard")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"message": "Login successful"})

}

func writeHTMLError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/html")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<div id="status" class="error">%s</div>`, message)
}

func main() {
	mux := http.NewServeMux()
	var err = loadServers()
	if err != nil {
		log.Fatalf("Error loading servers: %v", err)
	}
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("../frontend"))))
	mux.HandleFunc("/api/health", healthHandler)
	mux.HandleFunc("/api/login", loginHandler)
	mux.Handle("GET /api/servers", authMiddleware(http.HandlerFunc(serversHandler)))
	mux.HandleFunc("GET /api/servers/{id}/status", containerStatusHandler)
	mux.Handle("POST /api/servers/{id}/start", authMiddleware(http.HandlerFunc(startContainerHandler)))
	mux.Handle("POST /api/servers/{id}/stop", authMiddleware(http.HandlerFunc(stopContainerHandler)))
	mux.Handle("GET /dashboard", authMiddleware(http.HandlerFunc(getDashboardHandler)))
	mux.Handle("GET /dashboard/status/{id}", authMiddleware(http.HandlerFunc(getStatusFragmentHandler)))
	//http.Handle("POST /api/servers", authMiddleware(http.HandlerFunc(saveServers))) TODO

	log.Println("Starting server on :8080")
	log.Println("If everything goes acording to plan, nobody suffers")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatalf("Error starting server: %v", err)
	}
}

func getStatusFragmentHandler(w http.ResponseWriter, r *http.Request) {

	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	server, exists := getServer(id)
	if !exists {
		http.Error(w, "Server not found", http.StatusNotFound)
		return
	}

	tmpl, err := template.ParseFiles("../frontend/status-fragment.html")
	if err != nil {
		http.Error(w, "Error loading status fragment", http.StatusInternalServerError)
		log.Printf("Error loading status fragment template: %v", err)
		return
	}
	err = tmpl.Execute(w, server)
	if err != nil {
		http.Error(w, "Error rendering status fragment", http.StatusInternalServerError)
		log.Printf("Error rendering status fragment template: %v", err)
		return
	}

}

func getServer(id string) (Server, bool) {
	serversMutex.RLock()
	defer serversMutex.RUnlock()
	server, exists := servers[id]
	if !exists {
		log.Printf("Server with ID %s not found", id)
	}
	return server, exists
}

func getDashboardHandler(w http.ResponseWriter, r *http.Request) {
	server, exists := getServer("server1")
	if !exists {
		http.Error(w, "Server not found", http.StatusNotFound)
		return
	}
	tmpl, err := template.ParseFiles("../frontend/dashboard.html")
	if err != nil {
		http.Error(w, "Error loading dashboard", http.StatusInternalServerError)
		log.Printf("Error loading dashboard template: %v", err)
		return
	}
	err = tmpl.Execute(w, server)
	if err != nil {
		http.Error(w, "Error rendering dashboard", http.StatusInternalServerError)
		log.Printf("Error rendering dashboard template: %v", err)
		return
	}

}

func containerStatusHandler(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeHTMLError(w, http.StatusBadRequest, "Bad request")
		return
	}

	serversMutex.RLock()
	server, exists := servers[id]
	serversMutex.RUnlock()

	if !exists {
		http.Error(w, "Server not found", http.StatusNotFound)
		return
	}

	status, err := getContainerStatus(server.ContainerID)
	if err != nil {
		http.Error(w, "Error getting container status", http.StatusInternalServerError)
		log.Printf("Error getting container status for server %s: %v", id, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	response := map[string]string{"status": string(status)}
	json.NewEncoder(w).Encode(response)
}

type contextKey string

const userContextKey = contextKey("username")

func authMiddleware(next http.Handler) http.Handler {

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session_token")
		if err != nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		username, exists := sessions[cookie.Value]
		if !exists {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		ctx := context.WithValue(r.Context(), userContextKey, username)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func serversHandler(w http.ResponseWriter, r *http.Request) {
	username, ok := r.Context().Value(userContextKey).(string)
	if !ok {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	response := map[string]string{"message": "Hello, " + username + "! You have access to the servers endpoint."}

	json.NewEncoder(w).Encode(response)
}

func loadServers() error {

	data, err := os.ReadFile("servers.json")
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	err = json.Unmarshal(data, &servers)
	if err != nil {
		return err
	}

	return nil
}

func saveServers() error {

	serversData, err := json.MarshalIndent(servers, "", "  ")
	if err != nil {
		return err
	}

	err = os.WriteFile("servers.json", serversData, 0644)
	if err != nil {
		return err
	}

	return nil

}

func getContainerStats(containerID string) (cpu float64, mem float64, err error) {
	cmd := exec.Command("docker", "stats", "--no-stream", "--format", "{{.CPUPerc}},{{.MemPerc}}", containerID)
	output, err := cmd.Output()
	if err != nil {
		log.Printf("Error starting container %s: %v, output: %s", containerID, err, string(output))
		return
	}

	stats := string(output)
	stats = strings.TrimSuffix(stats, "\n")
	stats = strings.TrimSuffix(stats, "%")
	parts := strings.Split(stats, ",")
	if len(parts) != 2 {
		log.Printf("Unexpected output from docker stats: %s", string(output))
		return
	}

	cpu, err = strconv.ParseFloat(strings.TrimSuffix(parts[0], "%"), 64)
	if err != nil {
		log.Printf("Error parsing CPU stats: %v", err)
		return
	}

	mem, err = strconv.ParseFloat(strings.TrimSuffix(parts[1], "%"), 64)
	if err != nil {
		log.Printf("Error parsing memory stats: %v", err)
		return
	}

	return
}

func pollUntilStatus(id string, target ServerStatus) {
	for {
		time.Sleep(5 * time.Second)

		serversMutex.RLock()
		status, err := getContainerStatus(servers[id].ContainerID)
		serversMutex.RUnlock()
		if err != nil {
			log.Printf("Error polling container status for server %s: %v", id, err)
			return
		}

		serversMutex.Lock()
		server := servers[id]
		server.Status = status
		servers[id] = server
		serversMutex.Unlock()

		if status == target {
			if target == StatusRunning {
				go pollStats(id)
			}
			return
		}
	}
}

func pollStats(id string) {
	for {
		time.Sleep(5 * time.Second)
		serversMutex.Lock()
		if servers[id].Status != StatusRunning {
			serversMutex.Unlock()
			return
		}
		cpu, mem, err := getContainerStats(servers[id].ContainerID)
		serversMutex.Unlock()
		if err != nil {
			log.Printf("Error polling container stats for server %s: %v", id, err)
			continue
		}
		serversMutex.Lock()
		server := servers[id]
		server.Stats = &ServerStats{
			CPUUsage:    cpu,
			MemoryUsage: mem,
		}
		servers[id] = server
		serversMutex.Unlock()
	}
}

func getContainerStatus(containerID string) (ServerStatus, error) {
	cmd := exec.Command("docker", "inspect", "-f", "{{.State.Status}}|{{.State.Health.Status}}", containerID)
	output, err := cmd.Output()
	if err != nil {
		return StatusError, err
	}

	outputParts := strings.Split(string(output), "|")
	status := outputParts[0]
	status = strings.TrimSpace(status)
	health := outputParts[1]
	health = strings.TrimSpace(health)

	switch status {
	case "running":
		if status == "running" && health == "healthy" {
			return StatusRunning, nil
		} else if status == "running" && health == "starting" {
			return StatusStarting, nil
		} else if status == "running" && health == "unhealthy" {
			return StatusError, nil
		}
		return StatusRunning, nil
	case "created", "restarting":
		return StatusStarting, nil
	case "dead":
		return StatusError, nil
	case "Exited":
		return StatusStopped, nil
	default:
		return StatusStopped, nil
	}
}

func startContainerHandler(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	serversMutex.RLock()
	server, exists := servers[id]
	serversMutex.RUnlock()

	if !exists {
		http.Error(w, "Server not found", http.StatusNotFound)
		return
	}

	err := startContainer(server.ContainerID)
	if err != nil {
		http.Error(w, "Error starting container", http.StatusInternalServerError)
		log.Printf("Error starting container for server %s: %v", id, err)
		return
	}

	go pollUntilStatus(id, StatusRunning)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"message": "Starting container..."})
	log.Print("starting server on POST")

}

func startContainer(containerID string) error {
	cmd := exec.Command("docker", "start", containerID)
	output, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("Error starting container %s: %v, output: %s", containerID, err, string(output))
		return err
	}
	log.Printf("Container %s started successfully, output: %s", containerID, string(output))
	return nil
}

func stopContainerHandler(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	serversMutex.RLock()
	server, exists := servers[id]
	serversMutex.RUnlock()

	if !exists {
		http.Error(w, "Server not found", http.StatusNotFound)
		return
	}

	err := stopContainer(server.ContainerID)
	if err != nil {
		http.Error(w, "Error stopping container", http.StatusInternalServerError)
		log.Printf("Error stopping container for server %s: %v", id, err)
		return
	}
	go pollUntilStatus(id, StatusStopped)
	log.Print("Stopping serveron post")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"message": "Stopping container..."})
}

func stopContainer(containerID string) error {
	cmd := exec.Command("docker", "stop", containerID)
	output, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("Error stopping container %s: %v, output: %s", containerID, err, string(output))
		return err
	}
	log.Printf("Container %s stopped successfully, output: %s", containerID, string(output))
	return nil
}
