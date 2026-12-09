package platform

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

func (a *App) chatSSE(w http.ResponseWriter, r *http.Request) {
	body := bodyJSON(w, r)
	if body == nil {
		return
	}
	message, model, effort, err := chatInput(body)
	if err != nil {
		bad(w, 400, err.Error())
		return
	}
	uid := owner(r)
	chatID := stringVal(body["chat_id"])
	var c Chat
	if chatID != "" {
		c, err = a.chat(r.Context(), uid, chatID)
		if isNoRows(err) {
			bad(w, 404, "گفت‌وگو پیدا نشد.")
			return
		}
		if err != nil {
			failDB(w, err)
			return
		}
	} else {
		account := stringVal(body["account"])
		if !a.accountOwned(r.Context(), uid, account) {
			bad(w, 404, "حساب انتخاب‌شده در دسترس نیست.")
			return
		}
		c, err = a.newChat(r.Context(), uid, account, message)
		if err != nil {
			failDB(w, err)
			return
		}
	}
	if c.Locked {
		bad(w, 423, "گفتگو قفل است.")
		return
	}
	var p ProviderConfig
	if c.Account != "demo" {
		var found bool
		p, found = a.ownedProvider(r.Context(), uid, c.Account)
		if !found {
			bad(w, 404, "حساب گفتگو دیگر متصل نیست.")
			return
		}
	}
	history, err := a.chatContext(r.Context(), c.ID)
	if err != nil {
		failDB(w, err)
		return
	}
	userContent := any(message)
	if attached, provided := body["file_ids"]; provided {
		ids, ok := attached.([]any)
		if !ok || len(ids) > 8 {
			bad(w, 400, "شناسه فایل‌ها معتبر نیست.")
			return
		}
		chunks := []Resp{}
		for _, raw := range ids {
			fileID, ok := raw.(string)
			if !ok || fileID == "" || len(fileID) > 180 || !queryExists(a.db, r.Context(), `SELECT EXISTS(SELECT 1 FROM chat_events WHERE chat_id=$1 AND owner=$2 AND payload->>'fileId'=$3)`, c.ID, uid, fileID) {
				bad(w, 403, "فایل باید متعلق به همین گفتگو باشد.")
				return
			}
			chunks = append(chunks, Resp{"type": "input_file", "file_id": fileID})
		}
		if len(chunks) > 0 {
			chunks = append(chunks, Resp{"type": "text", "text": message})
			userContent = chunks
		}
	}
	history = append(history, Resp{"role": "user", "content": userContent})
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	flush, _ := w.(http.Flusher)
	event := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flush != nil {
			flush.Flush()
		}
	}
	event(Resp{"type": "chat", "chat": c})
	answer, resolved, err := a.generate(r.Context(), p, history, model, effort, func(text string) { event(Resp{"type": "delta", "text": text}) })
	if err != nil {
		event(Resp{"type": "error", "message": "پاسخ مدل کامل نشد؛ اتصال یا مدل را بررسی کن."})
		return
	}
	if err = a.saveTurn(r.Context(), c.ID, message, answer); err != nil {
		event(Resp{"type": "error", "message": "ذخیره پاسخ در پایگاه داده انجام نشد."})
		return
	}
	event(Resp{"type": "done", "result": Resp{"chat_id": c.ID, "account": c.Account, "message": answer, "model": resolved}})
}

type apiKey struct {
	Owner   string
	Account string
	Scope   string
	Target  sql.NullString
}

func (a *App) keyFromRequest(r *http.Request) (apiKey, bool) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer cgc_") {
		return apiKey{}, false
	}
	token := strings.TrimPrefix(h, "Bearer ")
	if len(token) != 68 {
		return apiKey{}, false
	}
	var k apiKey
	err := a.db.QueryRowContext(r.Context(), `SELECT owner,account,scope,target FROM api_keys WHERE digest=$1 AND revoked=false`, sha(token)).Scan(&k.Owner, &k.Account, &k.Scope, &k.Target)
	return k, err == nil
}
func (a *App) addKey(w http.ResponseWriter, r *http.Request) {
	body := bodyJSON(w, r)
	if body == nil {
		return
	}
	account := stringVal(body["account"])
	title := stringVal(body["title"])
	scope := stringVal(body["scope"])
	target := stringVal(body["target"])
	if account == "demo" || !a.accountOwned(r.Context(), owner(r), account) {
		bad(w, 400, "برای ساخت API Key یک حساب متصل انتخاب کنید.")
		return
	}
	if title == "" || len(title) > 80 || !strIn(scope, "new", "chat") {
		bad(w, 400, "عنوان یا نوع کلید معتبر نیست.")
		return
	}
	if scope == "chat" {
		c, err := a.chat(r.Context(), owner(r), target)
		if err != nil || c.Account != account {
			bad(w, 404, "گفتگوی متصل برای کلید پیدا نشد.")
			return
		}
	}
	if scope == "new" {
		target = ""
	}
	secret := "cgc_" + randomHex(32)
	id := "key_" + randomHex(12)
	var nullable any = nil
	if target != "" {
		nullable = target
	}
	_, err := a.db.ExecContext(r.Context(), `INSERT INTO api_keys(id,owner,account,title,scope,target,prefix,digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, owner(r), account, title, scope, nullable, secret[:14], sha(secret))
	if err != nil {
		failDB(w, err)
		return
	}
	send(w, 201, Resp{"id": id, "secret": secret})
}
func (a *App) revokeKey(w http.ResponseWriter, r *http.Request) {
	result, err := a.db.ExecContext(r.Context(), `UPDATE api_keys SET revoked=true WHERE id=$1 AND owner=$2 AND revoked=false`, r.PathValue("id"), owner(r))
	if err != nil {
		failDB(w, err)
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		bad(w, 404, "کلید پیدا نشد.")
		return
	}
	w.WriteHeader(204)
}
func (a *App) apiChat(w http.ResponseWriter, r *http.Request) {
	key, ok := a.keyFromRequest(r)
	if !ok {
		bad(w, 401, "Bearer API key معتبر لازم است.")
		return
	}
	body := bodyJSON(w, r)
	if body == nil {
		return
	}
	message, model, effort, err := chatInput(body)
	if err != nil {
		bad(w, 400, err.Error())
		return
	}
	var c Chat
	if key.Scope == "chat" {
		chatID := stringVal(body["chat_id"])
		if chatID == "" {
			chatID = key.Target.String
		}
		if chatID != key.Target.String {
			bad(w, 403, "کلید تنها برای گفتگو مشخص‌شده مجاز است.")
			return
		}
		c, err = a.chat(r.Context(), key.Owner, chatID)
		if err != nil || c.Account != key.Account {
			bad(w, 403, "دسترسی به گفتگو وجود ندارد.")
			return
		}
	} else {
		if stringVal(body["chat_id"]) != "" {
			bad(w, 403, "کلید گفتگوی جدید اجازه بازکردن گفتگوهای قبلی را ندارد.")
			return
		}
		c, err = a.newChat(r.Context(), key.Owner, key.Account, message)
		if err != nil {
			failDB(w, err)
			return
		}
	}
	if c.Locked {
		bad(w, 423, "گفتگو قفل است.")
		return
	}
	p, ok := a.ownedProvider(r.Context(), key.Owner, key.Account)
	if !ok {
		bad(w, 403, "حساب کلید قطع شده است.")
		return
	}
	messages, err := a.chatContext(r.Context(), c.ID)
	if err != nil {
		failDB(w, err)
		return
	}
	messages = append(messages, Resp{"role": "user", "content": message})
	reply, resolved, err := a.generate(r.Context(), p, messages, model, effort, nil)
	if err != nil {
		bad(w, 502, "پاسخ مدل قابل دریافت نیست.")
		return
	}
	if err = a.saveTurn(r.Context(), c.ID, message, reply); err != nil {
		failDB(w, err)
		return
	}
	send(w, 200, Resp{"chat_id": c.ID, "project": nil, "account": c.Account, "message": reply, "model": resolved})
}
func (a *App) apiReadChat(w http.ResponseWriter, r *http.Request) {
	key, ok := a.keyFromRequest(r)
	if !ok {
		bad(w, 401, "Bearer API key معتبر لازم است.")
		return
	}
	if key.Scope != "chat" || key.Target.String != r.PathValue("id") {
		bad(w, 403, "کلید برای این گفتگو مجاز نیست.")
		return
	}
	value, err := a.loadTranscript(r.Context(), key.Owner, r.PathValue("id"))
	if isNoRows(err) {
		bad(w, 404, "گفتگو موجود نیست.")
		return
	}
	if err != nil {
		failDB(w, err)
		return
	}
	send(w, 200, value)
}
func (a *App) apiModels(w http.ResponseWriter, r *http.Request) {
	key, ok := a.keyFromRequest(r)
	if !ok {
		bad(w, 401, "Bearer API key معتبر لازم است.")
		return
	}
	p, exists := a.ownedProvider(r.Context(), key.Owner, key.Account)
	if !exists {
		bad(w, 403, "حساب قطع شده است.")
		return
	}
	a.proxyModelList(w, r, p)
}

// apiCompletions provides an OpenAI-compatible JSON response for platform-issued cgc_ keys.
// This does not bypass engine authentication: ownership is checked in PostgreSQL first.
func (a *App) apiCompletions(w http.ResponseWriter, r *http.Request) {
	key, ok := a.keyFromRequest(r)
	if !ok {
		bad(w, 401, "کلید معتبر لازم است.")
		return
	}
	if key.Scope == "chat" {
		bad(w, 403, "برای این مسیر کلید گفتگوی جدید لازم است.")
		return
	}
	var input struct {
		Model           string `json:"model"`
		Messages        []Resp `json:"messages"`
		ReasoningEffort string `json:"reasoning_effort"`
		Stream          bool   `json:"stream"`
	}
	if !readJSON(w, r, 2<<20, &input) {
		return
	}
	if len(input.Messages) == 0 || len(input.Messages) > 60 {
		bad(w, 400, "پیام‌ها معتبر نیستند.")
		return
	}
	if input.Stream {
		bad(w, 400, "در این مسیر فعلاً فقط stream=false پشتیبانی می‌شود.")
		return
	}
	p, ok := a.ownedProvider(r.Context(), key.Owner, key.Account)
	if !ok {
		bad(w, 403, "حساب متصل نیست.")
		return
	}
	effort := input.ReasoningEffort
	if !strIn(effort, "", "low", "medium", "high", "xhigh") {
		bad(w, 400, "reasoning_effort معتبر نیست.")
		return
	}
	model := input.Model
	if model == "" {
		model = "auto"
	}
	answer, resolved, err := a.generate(r.Context(), p, input.Messages, model, effort, nil)
	if err != nil {
		bad(w, 502, "پاسخ موتور دریافت نشد.")
		return
	}
	send(w, 200, Resp{"id": "chatcmpl_" + randomHex(12), "object": "chat.completion", "model": resolved, "choices": []Resp{{"index": 0, "message": Resp{"role": "assistant", "content": answer}, "finish_reason": "stop"}}})
}
