package main

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// ── in-memory user store ──────────────────────────────────────────────────────
// Replace with PostgreSQL in the game service when you add persistence.
// For the gateway all we need is "does this user exist and is the password right".

type userRecord struct {
	Username     string
	PasswordHash string
}

var (
	usersMu sync.RWMutex
	users   = map[string]*userRecord{} // keyed by username
)

// ── request / response shapes ─────────────────────────────────────────────────

type authRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type authResponse struct {
	Token string `json:"token"`
	Error string `json:"error,omitempty"`
}

// ── register ──────────────────────────────────────────────────────────────────

func handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req authRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if req.Username == "" || req.Password == "" {
		jsonErr(w, "username and password required", http.StatusBadRequest)
		return
	}
	if len(req.Password) < 6 {
		jsonErr(w, "password must be at least 6 characters", http.StatusBadRequest)
		return
	}

	usersMu.Lock()
	defer usersMu.Unlock()

	if _, exists := users[req.Username]; exists {
		jsonErr(w, "username already taken", http.StatusConflict)
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		jsonErr(w, "internal error", http.StatusInternalServerError)
		return
	}

	users[req.Username] = &userRecord{
		Username:     req.Username,
		PasswordHash: string(hash),
	}

	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(authResponse{})
}

// ── login ─────────────────────────────────────────────────────────────────────

// handleLogin returns an http.HandlerFunc that closes over the JWT secret.
func handleLogin(jwtSecret string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req authRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			jsonErr(w, "invalid JSON", http.StatusBadRequest)
			return
		}

		usersMu.RLock()
		user, exists := users[req.Username]
		usersMu.RUnlock()

		if !exists {
			// Same error as wrong password — don't leak whether username exists
			jsonErr(w, "invalid credentials", http.StatusUnauthorized)
			return
		}

		if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
			jsonErr(w, "invalid credentials", http.StatusUnauthorized)
			return
		}

		// Issue JWT — expires in 24h
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"sub": req.Username,
			"iat": time.Now().Unix(),
			"exp": time.Now().Add(24 * time.Hour).Unix(),
		})
		signed, err := token.SignedString([]byte(jwtSecret))
		if err != nil {
			jsonErr(w, "internal error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(authResponse{Token: signed})
	}
}

// ── util ──────────────────────────────────────────────────────────────────────

func jsonErr(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(authResponse{Error: msg})
}
