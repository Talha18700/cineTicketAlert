package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type LoginPayload struct {
	UserId string `json:"user_id"`
}

type LoginResponse struct {
	Status  string `json:"status"`
	Code    int    `json:"code"`
	Data    string `json:"data"`
	Message string `json:"message"`
}

type AlertState struct {
	AlertSent bool `json:"alert_sent"`
}

const stateFile = "state.json"

func alreadyAlerted() bool {
	data, err := os.ReadFile(stateFile)
	if err != nil {
		return false
	}
	var st AlertState
	if err := json.Unmarshal(data, &st); err != nil {
		return false
	}
	return st.AlertSent
}

func markAlerted() {
	data, _ := json.MarshalIndent(AlertState{AlertSent: true}, "", "  ")
	if err := os.WriteFile(stateFile, data, 0644); err != nil {
		log.Println("Warning: could not save state.json:", err)
	}
}

func sendTelegram(botToken, chatID, message string) error {
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", botToken)
	resp, err := http.PostForm(endpoint, url.Values{
		"chat_id": {chatID},
		"text":    {message},
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("telegram API status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

func main() {
	botToken := os.Getenv("TELEGRAM_BOT_TOKEN")
	chatID := os.Getenv("TELEGRAM_CHAT_ID")
	keyword := strings.ToLower(os.Getenv("MOVIE_KEYWORD"))
	if keyword == "" {
		keyword = "doomsday"
	}

	if botToken == "" || chatID == "" {
		log.Fatal("Missing TELEGRAM_BOT_TOKEN or TELEGRAM_CHAT_ID environment variables")
	}

	if alreadyAlerted() {
		log.Println("Alert already sent previously. Skipping check.")
		return
	}

	client := &http.Client{Timeout: 20 * time.Second}

	// 1. Authenticate with Star Cineplex API
	loginBytes, err := json.Marshal(LoginPayload{UserId: "gg"})
	if err != nil {
		log.Fatal("Failed to marshal login payload:", err)
	}

	req, err := http.NewRequest(http.MethodPost, "https://cineplex-web-api.cineplexbd.com/api/v1/login", bytes.NewBuffer(loginBytes))
	if err != nil {
		log.Fatal("Failed to create login request:", err)
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := client.Do(req)
	if err != nil {
		log.Fatal("Login request failed:", err)
	}
	defer res.Body.Close()

	rb, err := io.ReadAll(res.Body)
	if err != nil {
		log.Fatal("Failed to read login response:", err)
	}

	var lRes LoginResponse
	if err := json.Unmarshal(rb, &lRes); err != nil || lRes.Code != 200 || lRes.Data == "" {
		log.Fatalf("Login failed (code=%d): %s", lRes.Code, lRes.Message)
	}

	// 2. Check all Star Cineplex branch locations (1 to 10) for the movie
	for loc := 1; loc <= 10; loc++ {
		payload := []byte(fmt.Sprintf(`{"location":%d}`, loc))
		mReq, err := http.NewRequest(http.MethodPost, "https://cineplex-web-api.cineplexbd.com/api/v1/movie-list", bytes.NewBuffer(payload))
		if err != nil {
			continue
		}
		mReq.Header.Set("Content-Type", "application/json")
		mReq.Header.Set("Authorization", "Bearer "+lRes.Data)

		mRes, err := client.Do(mReq)
		if err != nil {
			log.Printf("Location %d request failed: %v\n", loc, err)
			continue
		}
		movies, err := io.ReadAll(mRes.Body)
		mRes.Body.Close()
		if err != nil {
			continue
		}

		if strings.Contains(strings.ToLower(string(movies)), keyword) {
			msg := fmt.Sprintf(
				"🚨 STAR CINEPLEX TICKET ALERT!\n\nAvengers: Doomsday just appeared on Star Cineplex (Branch ID: %d)!\nBook now: https://starcineplex.com/showtimes",
				loc,
			)
			if err := sendTelegram(botToken, chatID, msg); err != nil {
				log.Fatal("Failed to send Telegram alert:", err)
			}
			markAlerted()
			log.Printf("Match found at location %d! Telegram alert sent.\n", loc)
			return
		}
	}

	log.Println("Not live yet across checked locations.")
}
