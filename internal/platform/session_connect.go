package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/ostaddehdari/chatgptclone/internal/chatgpt"
)

func (a *App) connectWithSession(w http.ResponseWriter, r *http.Request) {
	body := bodyJSON(w, r)
	if body == nil {
		return
	}
	sessionToken := stringVal(body["session_token"])
	if sessionToken == "" {
		bad(w, 400, "session_token الزامی است.")
		return
	}

	var existingID, existingEmail string
	var existingValid bool
	errCheck := a.db.QueryRowContext(r.Context(),
		`SELECT id, email, valid FROM session_accounts WHERE owner=$1 AND session_token=$2`,
		owner(r), sessionToken).Scan(&existingID, &existingEmail, &existingValid)
	if errCheck == nil {
		send(w, 200, Resp{
			"id":           existingID,
			"label":        existingEmail,
			"email":        existingEmail,
			"valid":        existingValid,
			"apiConnected": existingValid,
			"kind":         "session",
			"message":      "این session token قبلاً ثبت شده است.",
		})
		return
	}

	entry, err := chatgpt.GetSessionTokenManager().AddToken(sessionToken)
	if err != nil {
		bad(w, 502, fmt.Sprintf("خطا در افزودن توکن: %v", err))
		return
	}

	label := entry.Email
	if label == "" {
		label = "حساب ChatGPT"
	}

	id := "sess_" + randomHex(12)

	_, err = a.db.ExecContext(r.Context(),
		`INSERT INTO session_accounts(id, owner, session_token, access_token, email, valid, last_error, created_at, updated_at)
		 VALUES($1, $2, $3, $4, $5, $6, $7, now(), now())`,
		id, owner(r), sessionToken, entry.AccessToken, entry.Email, entry.Valid, entry.LastError)
	if err != nil {
		failDB(w, err)
		return
	}

	modelCount := 0
	if entry.Valid && entry.AccessToken != "" {
		p := ProviderConfig{
			URL:        "http://engine.internal",
			Label:      label,
			ServiceKey: entry.AccessToken,
		}
		checkCtx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		result, reqErr := a.upstream(checkCtx, p, "GET", "/v1/models", "", nil)
		if reqErr == nil {
			bodyBytes, _ := io.ReadAll(io.LimitReader(result.Body, 2<<20))
			result.Body.Close()
			if result.StatusCode == 200 {
				var models struct {
					Data []json.RawMessage `json:"data"`
				}
				if json.Unmarshal(bodyBytes, &models) == nil {
					modelCount = len(models.Data)
				}
			}
		}
	}

	resp := Resp{
		"id":           id,
		"label":        label,
		"email":        entry.Email,
		"valid":        entry.Valid,
		"apiConnected": entry.Valid,
		"kind":         "session",
		"modelCount":   modelCount,
	}
	if entry.LastError != "" {
		resp["error"] = entry.LastError
	}
	if !entry.Valid {
		resp["message"] = "session token نامعتبر یا منقضی است."
	} else {
		resp["message"] = fmt.Sprintf("حساب متصل شد — %d مدل در دسترس.", modelCount)
	}
	send(w, 201, resp)
}

func (a *App) refreshSessionAccount(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var sessionToken string
	err := a.db.QueryRowContext(r.Context(),
		`SELECT session_token FROM session_accounts WHERE id=$1 AND owner=$2`,
		id, owner(r)).Scan(&sessionToken)
	if err != nil {
		bad(w, 404, "حساب پیدا نشد.")
		return
	}

	mgr := chatgpt.GetSessionTokenManager()
	mgr.RefreshAll()

	var accessToken, email string
	var valid bool
	err = a.db.QueryRowContext(r.Context(),
		`SELECT access_token, email, valid FROM session_accounts WHERE id=$1`,
		id).Scan(&accessToken, &email, &valid)
	if err != nil {
		failDB(w, err)
		return
	}

	modelCount := 0
	if valid && accessToken != "" {
		p := ProviderConfig{
			URL:        "http://engine.internal",
			Label:      email,
			ServiceKey: accessToken,
		}
		checkCtx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		result, reqErr := a.upstream(checkCtx, p, "GET", "/v1/models", "", nil)
		if reqErr == nil {
			bodyBytes, _ := io.ReadAll(io.LimitReader(result.Body, 2<<20))
			result.Body.Close()
			if result.StatusCode == 200 {
				var models struct {
					Data []json.RawMessage `json:"data"`
				}
				if json.Unmarshal(bodyBytes, &models) == nil {
					modelCount = len(models.Data)
				}
			}
		}
	}

	send(w, 200, Resp{
		"id":           id,
		"valid":        valid,
		"apiConnected": valid,
		"modelCount":   modelCount,
	})
}
