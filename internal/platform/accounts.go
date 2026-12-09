package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

var defaultPreferences = map[string]any{"selectedAccount": "demo", "selectedModel": "auto", "reasoningEffort": "instant", "theme": "dark", "language": "fa", "voice": "marin", "speechModel": "gpt-4o-mini-tts", "autoSpeak": false}

func (a *App) preferences(r *http.Request) map[string]any {
	p := map[string]any{}
	for k, v := range defaultPreferences {
		p[k] = v
	}
	var raw []byte
	err := a.db.QueryRowContext(r.Context(), `SELECT data FROM ui_preferences WHERE owner=$1`, owner(r)).Scan(&raw)
	if err == nil {
		var persisted map[string]any
		if json.Unmarshal(raw, &persisted) == nil {
			for k, v := range persisted {
				p[k] = v
			}
		}
	}
	return p
}
func (a *App) accountOwned(ctx context.Context, uid, account string) bool {
	if account == "demo" {
		return true
	}
	if _, ok := a.cfg.Providers[account]; ok {
		return queryExists(a.db, ctx, `SELECT EXISTS(SELECT 1 FROM provider_claims WHERE owner=$1 AND provider_id=$2)`, uid, account)
	}
	return queryExists(a.db, ctx, `SELECT EXISTS(SELECT 1 FROM session_accounts WHERE id=$1 AND owner=$2)`, account, uid)
}
func (a *App) ownedProvider(ctx context.Context, uid, id string) (ProviderConfig, bool) {
	if p, ok := a.cfg.Providers[id]; ok {
		if a.accountOwned(ctx, uid, id) {
			return p, true
		}
		return ProviderConfig{}, false
	}
	var accessToken, email string
	err := a.db.QueryRowContext(ctx,
		`SELECT access_token, email FROM session_accounts WHERE id=$1 AND owner=$2 AND valid=true`,
		id, uid).Scan(&accessToken, &email)
	if err == nil && accessToken != "" {
		return ProviderConfig{
			URL:        "http://engine.internal",
			Label:      email,
			ServiceKey: accessToken,
		}, true
	}
	return ProviderConfig{}, false
}
func (a *App) accountRows(ctx context.Context, uid string) ([]Resp, []Resp, error) {
	accounts := []Resp{{"id": "demo", "label": "حساب نمونه", "demo": true}}
	directory := []Resp{{"id": "demo", "label": "حساب نمونه", "kind": "demo", "status": "demo", "apiConnected": false, "modelCount": nil}}
	rows, err := a.db.QueryContext(ctx, `SELECT provider_id FROM provider_claims WHERE owner=$1 ORDER BY created_at`, uid)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, nil, err
		}
		p, exists := a.cfg.Providers[id]
		if !exists {
			continue
		}
		accounts = append(accounts, Resp{"id": id, "label": p.Label, "demo": false})
		directory = append(directory, Resp{"id": id, "label": p.Label, "kind": "gateway", "status": "connected", "apiConnected": true, "modelCount": nil})
	}
	if rows.Err() != nil {
		return nil, nil, rows.Err()
	}
	srows, serr := a.db.QueryContext(ctx, `SELECT id, email, valid FROM session_accounts WHERE owner=$1 ORDER BY created_at`, uid)
	if serr != nil {
		return nil, nil, serr
	}
	defer srows.Close()
	for srows.Next() {
		var sid, semail string
		var svalid bool
		if serr = srows.Scan(&sid, &semail, &svalid); serr != nil {
			return nil, nil, serr
		}
		slabel := semail
		if slabel == "" {
			slabel = "حساب ChatGPT"
		}
		accounts = append(accounts, Resp{"id": sid, "label": slabel, "demo": false})
		directory = append(directory, Resp{"id": sid, "label": slabel, "kind": "session", "status": "connected", "apiConnected": svalid, "modelCount": nil, "planType": "ChatGPT"})
	}
	if srows.Err() != nil {
		return nil, nil, srows.Err()
	}
	return accounts, directory, nil
}
func (a *App) state(w http.ResponseWriter, r *http.Request) {
	uid := owner(r)
	accounts, directory, err := a.accountRows(r.Context(), uid)
	if err != nil {
		failDB(w, err)
		return
	}
	arches := []Resp{}
	rows, err := a.db.QueryContext(r.Context(), `SELECT id,label,metadata,extract(epoch from created_at)*1000 FROM session_archives WHERE owner=$1 ORDER BY created_at DESC`, uid)
	if err != nil {
		failDB(w, err)
		return
	}
	for rows.Next() {
		var id, label string
		var metadata []byte
		var created float64
		if err = rows.Scan(&id, &label, &metadata, &created); err != nil {
			break
		}
		row := Resp{"id": id, "label": label, "createdAt": int64(created), "status": "archived", "apiConnected": false}
		_ = json.Unmarshal(metadata, &row)
		arches = append(arches, row)
		merged := Resp{"id": id, "label": label, "kind": "archive", "status": "archived", "apiConnected": false, "modelCount": nil}
		for k, v := range row {
			merged[k] = v
		}
		directory = append(directory, merged)
	}
	rows.Close()
	if err != nil {
		failDB(w, err)
		return
	}
	chats := []Resp{}
	crows, err := a.db.QueryContext(r.Context(), `SELECT id,title,account,pinned,archived,locked,extract(epoch from created_at)*1000,extract(epoch from updated_at)*1000 FROM chats WHERE owner=$1 ORDER BY pinned DESC,updated_at DESC`, uid)
	if err != nil {
		failDB(w, err)
		return
	}
	for crows.Next() {
		var id, title, account string
		var pin, archive, lock bool
		var created, updated float64
		if err = crows.Scan(&id, &title, &account, &pin, &archive, &lock, &created, &updated); err != nil {
			break
		}
		chats = append(chats, Resp{"id": id, "owner": uid, "title": title, "account": account, "project": nil, "pinned": pin, "archived": archive, "locked": lock, "createdAt": int64(created), "updatedAt": int64(updated)})
	}
	crows.Close()
	if err != nil {
		failDB(w, err)
		return
	}
	keys := []Resp{}
	krows, err := a.db.QueryContext(r.Context(), `SELECT id,title,account,scope,target,prefix,revoked FROM api_keys WHERE owner=$1 ORDER BY created_at DESC`, uid)
	if err != nil {
		failDB(w, err)
		return
	}
	for krows.Next() {
		var id, title, account, scope, prefix string
		var target sql.NullString
		var revoked bool
		if err = krows.Scan(&id, &title, &account, &scope, &target, &prefix, &revoked); err != nil {
			break
		}
		keys = append(keys, Resp{"id": id, "title": title, "account": account, "scope": scope, "target": target.String, "prefix": prefix, "revoked": revoked})
	}
	krows.Close()
	if err != nil {
		failDB(w, err)
		return
	}
	send(w, 200, Resp{"accounts": accounts, "accountDirectory": directory, "sessionArchives": arches, "sessionArchivesEnabled": true, "projects": []any{}, "chats": chats, "keys": keys, "preferences": a.preferences(r), "operations": []any{}, "novncLink": nil})
}
func (a *App) savePreferences(w http.ResponseWriter, r *http.Request) {
	p := a.preferences(r)
	body := bodyJSON(w, r)
	if body == nil {
		return
	}
	for k, v := range body {
		if _, allowed := defaultPreferences[k]; allowed {
			p[k] = v
		}
	}
	acc := stringVal(p["selectedAccount"])
	if !a.accountOwned(r.Context(), owner(r), acc) {
		bad(w, 400, "حساب انتخاب‌شده متصل نیست.")
		return
	}
	if p["theme"] != "light" && p["theme"] != "dark" {
		bad(w, 400, "تم معتبر نیست.")
		return
	}
	if !strIn(stringVal(p["language"]), "fa", "en", "ar", "auto") || !strIn(stringVal(p["reasoningEffort"]), "instant", "low", "medium", "high", "xhigh") {
		bad(w, 400, "تنظیمات زبان یا تفکر معتبر نیست.")
		return
	}
	raw, _ := json.Marshal(p)
	if _, err := a.db.ExecContext(r.Context(), `INSERT INTO ui_preferences(owner,data) VALUES($1,$2) ON CONFLICT(owner) DO UPDATE SET data=$2`, owner(r), string(raw)); err != nil {
		failDB(w, err)
		return
	}
	send(w, 200, p)
}
func strIn(x string, values ...string) bool {
	for _, v := range values {
		if x == v {
			return true
		}
	}
	return false
}
func (a *App) connectAccount(w http.ResponseWriter, r *http.Request) {
	body := bodyJSON(w, r)
	if body == nil {
		return
	}
	code := stringVal(body["code"])
	id := ""
	var p ProviderConfig
	for key, value := range a.cfg.Providers {
		if same(value.ConnectCode, code) {
			id = key
			p = value
			break
		}
	}
	if id == "" {
		bad(w, 403, "کد اتصال معتبر نیست.")
		return
	}
	checkCtx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result, requestErr := a.upstream(checkCtx, p, "GET", "/v1/models", "", nil)
	if requestErr != nil {
		bad(w, 502, "دسترسی به مدل‌های حساب تأیید نشد.")
		return
	}
	bodyBytes, readErr := io.ReadAll(io.LimitReader(result.Body, 2<<20))
	result.Body.Close()
	if result.StatusCode != 200 || readErr != nil {
		bad(w, 502, "درگاه مدل‌ها را برنگرداند.")
		return
	}
	var models struct {
		Data []json.RawMessage `json:"data"`
	}
	if json.Unmarshal(bodyBytes, &models) != nil || len(models.Data) == 0 {
		bad(w, 502, "هیچ مدل قابل استفاده‌ای تأیید نشد.")
		return
	}
	// Atomic exclusive claim. A provider account cannot be shared between unrelated users.
	_, err := a.db.ExecContext(r.Context(), `INSERT INTO provider_claims(provider_id,owner) VALUES($1,$2) ON CONFLICT(provider_id) DO NOTHING`, id, owner(r))
	if err != nil {
		failDB(w, err)
		return
	}
	if !a.accountOwned(r.Context(), owner(r), id) {
		bad(w, 409, "این اتصال متعلق به کاربر دیگری است.")
		return
	}
	send(w, 201, Resp{"id": id, "label": p.Label, "demo": false, "modelCount": len(models.Data)})
}
func (a *App) disconnectAccount(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("account")
	if id == "demo" {
		bad(w, 403, "حساب نمونه حذف نمی‌شود.")
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		failDB(w, err)
		return
	}
	defer tx.Rollback()
	var exists string
	err = tx.QueryRowContext(r.Context(), `DELETE FROM provider_claims WHERE provider_id=$1 AND owner=$2 RETURNING provider_id`, id, owner(r)).Scan(&exists)
	if isNoRows(err) {
		var sexists string
		err = tx.QueryRowContext(r.Context(), `DELETE FROM session_accounts WHERE id=$1 AND owner=$2 RETURNING id`, id, owner(r)).Scan(&sexists)
		if isNoRows(err) {
			bad(w, 404, "حساب متصل پیدا نشد.")
			return
		}
	}
	if err != nil {
		failDB(w, err)
		return
	}
	_, err = tx.ExecContext(r.Context(), `UPDATE api_keys SET revoked=true WHERE account=$1 AND owner=$2`, id, owner(r))
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `UPDATE ui_preferences SET data=jsonb_set(data,'{selectedAccount}','"demo"'::jsonb) WHERE owner=$1 AND data->>'selectedAccount'=$2`, owner(r), id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		failDB(w, err)
		return
	}
	w.WriteHeader(204)
}

var modelPattern = regexp.MustCompile(`^[A-Za-z0-9_.:/-]{1,120}$`)

func (a *App) models(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("account")
	if id == "demo" {
		send(w, 200, Resp{"object": "list", "data": []Resp{{"id": "auto", "object": "model", "owned_by": "demo"}}})
		return
	}
	p, ok := a.ownedProvider(r.Context(), owner(r), id)
	if !ok {
		bad(w, 404, "حساب متصل پیدا نشد.")
		return
	}
	a.proxyModelList(w, r, p)
}
func (a *App) addArchive(w http.ResponseWriter, r *http.Request) {
	body := bodyJSON(w, r)
	if body == nil {
		return
	}
	label := stringVal(body["label"])
	raw := stringVal(body["sessionJson"])
	if label == "" || len(label) > 80 || len(raw) > 1500000 {
		bad(w, 400, "نام یا حجم JSON معتبر نیست.")
		return
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || doc == nil {
		bad(w, 400, "JSON معتبر نیست.")
		return
	}
	account, ok := doc["account"].(map[string]any)
	if !ok || stringVal(account["id"]) == "" {
		bad(w, 400, "account.id در JSON وجود ندارد.")
		return
	}
	sensitive := []string{}
	for _, k := range []string{"accessToken", "sessionToken", "refreshToken", "idToken", "access_token", "session_token", "refresh_token"} {
		if _, ok := doc[k]; ok {
			sensitive = append(sensitive, k)
		}
	}
	sort.Strings(sensitive)
	exp := stringVal(doc["expires"])
	if exp != "" {
		if _, err := time.Parse(time.RFC3339Nano, exp); err != nil {
			exp = ""
		}
	}
	meta := Resp{"accountId": stringVal(account["id"]), "planType": stringVal(account["planType"]), "structure": stringVal(account["structure"]), "workspaceType": stringVal(account["workspaceType"]), "organizationId": stringVal(account["organizationId"]), "expiresAt": nil, "sensitiveFields": sensitive, "hasPrivateSessionField": false, "hasAccessTokenField": false, "hasRefreshTokenField": false}
	if exp != "" {
		meta["expiresAt"] = exp
	}
	for _, k := range sensitive {
		if strings.Contains(strings.ToLower(k), "session") {
			meta["hasPrivateSessionField"] = true
		}
		if strings.Contains(strings.ToLower(k), "access") {
			meta["hasAccessTokenField"] = true
		}
		if strings.Contains(strings.ToLower(k), "refresh") {
			meta["hasRefreshTokenField"] = true
		}
	}
	encrypted, err := a.cfg.encrypt(raw)
	if err != nil {
		bad(w, 500, "رمزنگاری ممکن نیست.")
		return
	}
	metadata, _ := json.Marshal(meta)
	id := "ses_" + randomHex(12)
	_, err = a.db.ExecContext(r.Context(), `INSERT INTO session_archives(id,owner,label,metadata,ciphertext) VALUES($1,$2,$3,$4,$5)`, id, owner(r), label, string(metadata), encrypted)
	if err != nil {
		failDB(w, err)
		return
	}
	response := Resp{"id": id, "label": label, "status": "archived", "apiConnected": false}
	for k, v := range meta {
		response[k] = v
	}
	send(w, 201, response)
}
func (a *App) removeArchive(w http.ResponseWriter, r *http.Request) {
	result, err := a.db.ExecContext(r.Context(), `DELETE FROM session_archives WHERE id=$1 AND owner=$2`, r.PathValue("id"), owner(r))
	if err != nil {
		failDB(w, err)
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		bad(w, 404, "بایگانی پیدا نشد.")
		return
	}
	w.WriteHeader(204)
}
