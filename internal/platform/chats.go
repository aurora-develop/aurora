package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Chat struct {
	ID        string `json:"id"`
	Owner     string `json:"owner"`
	Title     string `json:"title"`
	Account   string `json:"account"`
	Project   any    `json:"project"`
	Pinned    bool   `json:"pinned"`
	Archived  bool   `json:"archived"`
	Locked    bool   `json:"locked"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

func (a *App) chat(ctx context.Context, uid, id string) (Chat, error) {
	c := Chat{}
	var created, updated float64
	err := a.db.QueryRowContext(ctx, `SELECT id,owner,title,account,pinned,archived,locked,extract(epoch from created_at)*1000,extract(epoch from updated_at)*1000 FROM chats WHERE id=$1 AND owner=$2`, id, uid).Scan(&c.ID, &c.Owner, &c.Title, &c.Account, &c.Pinned, &c.Archived, &c.Locked, &created, &updated)
	c.CreatedAt = int64(created)
	c.UpdatedAt = int64(updated)
	return c, err
}
func (a *App) newChat(ctx context.Context, uid, account, title string) (Chat, error) {
	if title == "" {
		title = "گفت‌وگوی جدید"
	}
	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	id := "chat_" + randomHex(12)
	_, err := a.db.ExecContext(ctx, `INSERT INTO chats(id,owner,account,title) VALUES($1,$2,$3,$4)`, id, uid, account, title)
	if err != nil {
		return Chat{}, err
	}
	return a.chat(ctx, uid, id)
}
func (a *App) createChat(w http.ResponseWriter, r *http.Request) {
	body := bodyJSON(w, r)
	if body == nil {
		return
	}
	acc := stringVal(body["account"])
	if !a.accountOwned(r.Context(), owner(r), acc) {
		bad(w, 404, "حساب انتخاب‌شده در دسترس نیست.")
		return
	}
	c, err := a.newChat(r.Context(), owner(r), acc, stringVal(body["title"]))
	if err != nil {
		failDB(w, err)
		return
	}
	send(w, 201, c)
}
func (a *App) loadTranscript(ctx context.Context, uid, id string) (Resp, error) {
	c, err := a.chat(ctx, uid, id)
	if err != nil {
		return nil, err
	}
	messages := []Resp{}
	rows, err := a.db.QueryContext(ctx, `SELECT role,content,extract(epoch from created_at)*1000 FROM messages WHERE chat_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var role, text string
		var at float64
		if err = rows.Scan(&role, &text, &at); err != nil {
			break
		}
		messages = append(messages, Resp{"role": role, "content": text, "createdAt": int64(at)})
	}
	rows.Close()
	if err != nil {
		return nil, err
	}
	events := []Resp{}
	erows, err := a.db.QueryContext(ctx, `SELECT id,payload,extract(epoch from created_at)*1000 FROM chat_events WHERE owner=$1 AND chat_id=$2 ORDER BY id`, uid, id)
	if err != nil {
		return nil, err
	}
	for erows.Next() {
		var key int64
		var raw []byte
		var at float64
		if err = erows.Scan(&key, &raw, &at); err != nil {
			break
		}
		var event Resp
		_ = json.Unmarshal(raw, &event)
		if event == nil {
			event = Resp{}
		}
		event["eventId"] = key
		event["createdAt"] = int64(at)
		events = append(events, event)
	}
	erows.Close()
	if err != nil {
		return nil, err
	}
	value := Resp{"id": c.ID, "owner": c.Owner, "title": c.Title, "account": c.Account, "project": nil, "pinned": c.Pinned, "archived": c.Archived, "locked": c.Locked, "createdAt": c.CreatedAt, "updatedAt": c.UpdatedAt, "messages": messages, "events": events}
	return value, nil
}
func (a *App) readChat(w http.ResponseWriter, r *http.Request) {
	v, err := a.loadTranscript(r.Context(), owner(r), r.PathValue("id"))
	if isNoRows(err) {
		bad(w, 404, "گفت‌وگو وجود ندارد.")
		return
	}
	if err != nil {
		failDB(w, err)
		return
	}
	send(w, 200, v)
}
func (a *App) patchChat(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	c, err := a.chat(r.Context(), owner(r), id)
	if isNoRows(err) {
		bad(w, 404, "گفت‌وگو پیدا نشد.")
		return
	}
	if err != nil {
		failDB(w, err)
		return
	}
	body := bodyJSON(w, r)
	if body == nil {
		return
	}
	changed := false
	for _, field := range []string{"pinned", "archived", "locked"} {
		if value, exists := body[field]; exists {
			v, ok := value.(bool)
			if !ok {
				bad(w, 400, "وضعیت گفتگو باید true یا false باشد.")
				return
			}
			switch field {
			case "pinned":
				c.Pinned = v
			case "archived":
				c.Archived = v
			case "locked":
				c.Locked = v
			}
			changed = true
		}
	}
	if value, exists := body["title"]; exists {
		title := stringVal(value)
		if title == "" || len([]rune(title)) > 80 {
			bad(w, 400, "عنوان گفتگو معتبر نیست.")
			return
		}
		c.Title = title
		changed = true
	}
	if !changed {
		bad(w, 400, "تغییری ارسال نشده است.")
		return
	}
	_, err = a.db.ExecContext(r.Context(), `UPDATE chats SET title=$1,pinned=$2,archived=$3,locked=$4,updated_at=now() WHERE id=$5 AND owner=$6`, c.Title, c.Pinned, c.Archived, c.Locked, id, owner(r))
	if err != nil {
		failDB(w, err)
		return
	}
	c, err = a.chat(r.Context(), owner(r), id)
	if err != nil {
		failDB(w, err)
		return
	}
	send(w, 200, c)
}
func (a *App) deleteChat(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		failDB(w, err)
		return
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(r.Context(), `UPDATE api_keys SET revoked=true WHERE owner=$1 AND target=$2 AND scope='chat'`, owner(r), id)
	if err != nil {
		failDB(w, err)
		return
	}
	result, err := tx.ExecContext(r.Context(), `DELETE FROM chats WHERE id=$1 AND owner=$2`, id, owner(r))
	if err != nil {
		failDB(w, err)
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		bad(w, 404, "گفت‌وگو پیدا نشد.")
		return
	}
	if err = tx.Commit(); err != nil {
		failDB(w, err)
		return
	}
	w.WriteHeader(204)
}
func (a *App) addEvent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	c, err := a.chat(r.Context(), owner(r), id)
	if isNoRows(err) {
		bad(w, 404, "گفت‌وگو پیدا نشد.")
		return
	}
	if err != nil {
		failDB(w, err)
		return
	}
	if c.Locked {
		bad(w, 423, "گفتگو قفل است.")
		return
	}
	body := bodyJSON(w, r)
	if body == nil {
		return
	}
	kind := stringVal(body["kind"])
	role := stringVal(body["role"])
	if !strIn(kind, "text", "image", "audio", "file") || !strIn(role, "user", "assistant") {
		bad(w, 400, "رویداد معتبر نیست.")
		return
	}
	safe := Resp{"kind": kind, "role": role}
	for _, k := range []string{"text", "title", "mode", "mediaId", "url", "fileId", "fileName"} {
		v := stringVal(body[k])
		if len(v) > 30000 {
			bad(w, 413, "فیلد بیش از اندازه بزرگ است.")
			return
		}
		if k == "url" && v != "" && !strings.HasPrefix(v, "https://") {
			v = ""
		}
		safe[k] = v
	}
	if mediaID := stringVal(safe["mediaId"]); mediaID != "" && !queryExists(a.db, r.Context(), `SELECT EXISTS(SELECT 1 FROM media_objects WHERE id=$1 AND owner=$2)`, mediaID, owner(r)) {
		bad(w, 404, "رسانه متعلق به کاربر نیست.")
		return
	}
	raw, _ := json.Marshal(safe)
	var eventID int64
	err = a.db.QueryRowContext(r.Context(), `INSERT INTO chat_events(owner,chat_id,payload) VALUES($1,$2,$3) RETURNING id`, owner(r), id, string(raw)).Scan(&eventID)
	if err == nil {
		_, err = a.db.ExecContext(r.Context(), `UPDATE chats SET updated_at=now() WHERE id=$1`, id)
	}
	if err != nil {
		failDB(w, err)
		return
	}
	send(w, 201, Resp{"id": eventID, "createdAt": time.Now().UnixMilli()})
}
func (a *App) chatContext(ctx context.Context, id string) ([]Resp, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT role,content FROM (SELECT id,role,content FROM messages WHERE chat_id=$1 ORDER BY id DESC LIMIT 24) recent ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Resp{}
	for rows.Next() {
		var role, text string
		if err = rows.Scan(&role, &text); err != nil {
			return nil, err
		}
		out = append(out, Resp{"role": role, "content": text})
	}
	return out, rows.Err()
}
func (a *App) saveTurn(ctx context.Context, id, input, answer string) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO messages(chat_id,role,content) VALUES ($1,'user',$2),($1,'assistant',$3)`, id, input, answer); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE chats SET updated_at=now() WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit()
}
func chatInput(body map[string]any) (message, model, effort string, err error) {
	message = stringVal(body["message"])
	model = stringVal(body["model"])
	if model == "" {
		model = "auto"
	}
	effort = stringVal(body["reasoning_effort"])
	if message == "" || len(message) > 30000 || !modelPattern.MatchString(model) || effort != "" && !strIn(effort, "low", "medium", "high", "xhigh") {
		err = fmt.Errorf("متن، مدل یا سطح تفکر معتبر نیست.")
	}
	return
}
