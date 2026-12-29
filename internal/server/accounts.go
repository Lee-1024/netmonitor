package server

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"
)

const sessionCookie = "netmonitor_session"

func (p *Platform) finishOpen() (*Platform, error) {
	if err := p.initUpgradeControl(); err != nil {
		_ = p.Close()
		return nil, err
	}
	p.ingestSlots = make(chan struct{}, 8)
	if !p.opts.Accounts {
		return p, nil
	}
	p.loginSlots = make(chan struct{}, 2)
	err := p.initAccounts(p.opts.BootstrapPassword)
	p.opts.BootstrapPassword = ""
	if err != nil {
		_ = p.Close()
		return nil, err
	}
	return p, nil
}

var usernamePattern = regexp.MustCompile("^[a-zA-Z0-9_.-]{1,64}$")

func passwordHash(password, salt string) string {
	key, _ := pbkdf2.Key(sha256.New, password, []byte(salt), 600000, 32)
	return hex.EncodeToString(key)
}

func (p *Platform) initAccounts(password string) error {
	for _, statement := range []string{
		"CREATE TABLE IF NOT EXISTS console_users (username TEXT PRIMARY KEY, salt TEXT NOT NULL, password_hash TEXT NOT NULL)",
		"CREATE TABLE IF NOT EXISTS console_sessions (digest TEXT PRIMARY KEY, username TEXT NOT NULL REFERENCES console_users(username), expires BIGINT NOT NULL)",
	} {
		if _, err := p.db.Exec(statement); err != nil {
			return err
		}
	}
	// 旧版账号均为管理员。新账号必须显式写入角色。
	rows, err := p.db.Query("SELECT * FROM console_users LIMIT 0")
	if err != nil {
		return err
	}
	columns, err := rows.Columns()
	rows.Close()
	if err != nil {
		return err
	}
	if !slices.Contains(columns, "role") {
		if _, err = p.db.Exec("ALTER TABLE console_users ADD COLUMN role TEXT NOT NULL DEFAULT 'admin'"); err != nil {
			return err
		}
	}
	var count int
	if err := p.db.QueryRow("SELECT COUNT(*) FROM console_users").Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return nil
	}
	if len(password) < 12 || len(password) > 256 {
		return fmt.Errorf("首次启动请在服务端 YAML 的 auth.bootstrap_password 中设置 12 至 256 字节的管理员密码")
	}
	return p.createUser(context.Background(), "admin", password, "admin")
}

func (p *Platform) createUser(ctx context.Context, name, password, role string) error {
	var saltBytes [16]byte
	if _, err := rand.Read(saltBytes[:]); err != nil {
		return err
	}
	salt := hex.EncodeToString(saltBytes[:])
	_, err := p.db.ExecContext(ctx, p.bind("INSERT INTO console_users(username,salt,password_hash,role) VALUES(?,?,?,?)"), name, salt, passwordHash(password, salt), role)
	return err
}

func (p *Platform) role(r *http.Request, user string) string {
	if user == "" {
		return ""
	}
	var role string
	if p.db.QueryRowContext(r.Context(), p.bind("SELECT role FROM console_users WHERE username=?"), user).Scan(&role) != nil {
		return ""
	}
	return role
}

func (p *Platform) sessionUser(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || len(cookie.Value) != 64 {
		return ""
	}
	digest := sha256.Sum256([]byte(cookie.Value))
	var user string
	_ = p.db.QueryRowContext(r.Context(), p.bind("SELECT username FROM console_sessions WHERE digest=? AND expires>?"), hex.EncodeToString(digest[:]), time.Now().Unix()).Scan(&user)
	return user
}

func (p *Platform) login(w http.ResponseWriter, r *http.Request) {
	var input struct{ Username, Password string }
	if readJSON(w, r, &input) != nil || !usernamePattern.MatchString(input.Username) || len(input.Password) > 256 {
		writeJSON(w, 400, map[string]string{"error": "登录参数无效"})
		return
	}
	// 限制并行密码校验，防止突发请求占满 CPU。
	select {
	case p.loginSlots <- struct{}{}:
		defer func() { <-p.loginSlots }()
	default:
		writeJSON(w, 429, map[string]string{"error": "登录请求过多"})
		return
	}
	salt, hash := "missing-user", ""
	_ = p.db.QueryRowContext(r.Context(), p.bind("SELECT salt,password_hash FROM console_users WHERE username=?"), input.Username).Scan(&salt, &hash)
	if subtle.ConstantTimeCompare([]byte(passwordHash(input.Password, salt)), []byte(hash)) != 1 {
		writeJSON(w, 401, map[string]string{"error": "用户名或密码错误"})
		return
	}
	var tokenBytes [32]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		p.failure(w, err)
		return
	}
	token := hex.EncodeToString(tokenBytes[:])
	digest := sha256.Sum256([]byte(token))
	expires := time.Now().Add(8 * time.Hour)
	if _, err := p.db.ExecContext(r.Context(), p.bind("DELETE FROM console_sessions WHERE expires<=?"), time.Now().Unix()); err != nil {
		p.failure(w, err)
		return
	}
	if _, err := p.db.ExecContext(r.Context(), p.bind("INSERT INTO console_sessions VALUES(?,?,?)"), hex.EncodeToString(digest[:]), input.Username, expires.Unix()); err != nil {
		p.failure(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: p.opts.SecureCookie, SameSite: http.SameSiteStrictMode, Expires: expires})
	writeJSON(w, 200, map[string]string{"username": input.Username})
}

func (p *Platform) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		digest := sha256.Sum256([]byte(cookie.Value))
		if _, err = p.db.ExecContext(r.Context(), p.bind("DELETE FROM console_sessions WHERE digest=?"), hex.EncodeToString(digest[:])); err != nil {
			p.failure(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true, Secure: p.opts.SecureCookie, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(204)
}

func (p *Platform) users(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		var input struct{ Username, Password, Role string }
		if readJSON(w, r, &input) != nil || !usernamePattern.MatchString(input.Username) || len(input.Password) < 12 || len(input.Password) > 256 {
			writeJSON(w, 400, map[string]string{"error": "用户名须为 1–64 位字母、数字或 ._-，密码须为 12–256 字节"})
			return
		}
		if input.Role == "" {
			input.Role = "viewer"
		}
		if !slices.Contains([]string{"admin", "analyst", "viewer"}, input.Role) {
			writeJSON(w, 400, map[string]string{"error": "角色无效"})
			return
		}
		if err := p.createUser(r.Context(), input.Username, input.Password, input.Role); err != nil {
			p.failure(w, err)
			return
		}
		writeJSON(w, 201, map[string]string{"username": input.Username})
		return
	}
	rows, err := p.db.QueryContext(r.Context(), "SELECT username,role FROM console_users ORDER BY username")
	if err != nil {
		p.failure(w, err)
		return
	}
	defer rows.Close()
	names := []string{}
	roles := map[string]string{}
	for rows.Next() {
		var name, role string
		if err = rows.Scan(&name, &role); err != nil {
			p.failure(w, err)
			return
		}
		names = append(names, name)
		roles[name] = role
	}
	if err = rows.Err(); err != nil {
		p.failure(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": names, "roles": roles})
}

func allowedConsole(role string, r *http.Request) bool {
	if role == "admin" {
		return true
	}
	if (role != "analyst" && role != "viewer") || r.Method != "GET" {
		return false
	}
	switch r.URL.Path {
	case "/api/v1/events":
		return !r.URL.Query().Has("export") || role == "analyst"
	case "/api/v1/live", "/api/v1/hosts", "/api/v1/stats", "/api/v1/connection-trends", "/api/v1/releases", "/api/v1/upgrades":
		return true
	}
	return false
}
