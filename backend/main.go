package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"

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
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	if credentials.Username == "" || credentials.Password == "" {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	if credentials.Username != placeholderUsername.Username {
		http.Error(w, "Invalid Credentials", http.StatusUnauthorized)
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(placeholderUsername.PasswordHash), []byte(credentials.Password)); err != nil {
		http.Error(w, "Invalid Credentials", http.StatusUnauthorized)
		return
	}

	token, err := generateToken()
	if err != nil {
		http.Error(w, "Internal server error", http.StatusInternalServerError)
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
	mux.HandleFunc("POST /api/servers/{id}/start", startContainerHandler)
	mux.HandleFunc("POST /api/servers/{id}/stop", stopContainerHandler)
	mux.Handle("GET /dashboard", authMiddleware(http.HandlerFunc(getDashboardHandler)))
	//http.Handle("POST /api/servers", authMiddleware(http.HandlerFunc(saveServers))) TODO

	log.Println("Starting server on :8080")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatalf("Error starting server: %v", err)
	}
}

func getDashboardHandler(w http.ResponseWriter, r *http.Request) {
	http.ServeFile(w, r, "../frontend/dashboard.html")
}

func containerStatusHandler(w http.ResponseWriter, r *http.Request) {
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

func getContainerStatus(containerID string) (ServerStatus, error) {
	cmd := exec.Command("docker", "inspect", "-f", "{{.State.Status}}", containerID)
	output, err := cmd.Output()
	if err != nil {
		return StatusError, err
	}
	status := strings.TrimSpace(string(output))

	switch status {
	case "running":
		return StatusRunning, nil
	case "created", "restarting":
		return StatusStarting, nil
	case "dead":
		return StatusError, nil
	case "exited":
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
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"message": "Starting container..."})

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
