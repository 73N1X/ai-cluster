package main

import (
	"crypto/subtle"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const adminCookie = "__Secure-ai_cluster_admin"
const adminTTL = 8 * time.Hour

type adminSession struct {
	CSRF    string
	Expires time.Time
}

var adminMu sync.Mutex
var adminSessions = map[string]adminSession{}
var adminAttempts []time.Time
var adminUser, adminHash, adminOrigin string

func initDashboard(mux *http.ServeMux) error {
	adminUser = os.Getenv("CLUSTER_ADMIN_USER")
	adminHash = os.Getenv("CLUSTER_ADMIN_HASH")
	adminOrigin = os.Getenv("CLUSTER_ADMIN_ORIGIN")
	if adminUser == "" && adminHash == "" {
		log.Print("Dashboard disabled: no admin credentials")
		return nil
	}
	if adminUser == "" || adminOrigin == "" {
		return fmt.Errorf("incomplete dashboard configuration")
	}
	if _, err := bcrypt.Cost([]byte(adminHash)); err != nil {
		return fmt.Errorf("invalid admin bcrypt hash: %w", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS admin_audit (id INTEGER PRIMARY KEY, created_at INTEGER NOT NULL, action TEXT NOT NULL, target TEXT NOT NULL)`); err != nil {
		return err
	}
	mux.HandleFunc("GET /admin/{$}", adminGuard(adminOverview))
	mux.HandleFunc("GET /admin/login", adminLoginPage)
	mux.HandleFunc("POST /admin/login", adminLogin)
	mux.HandleFunc("POST /admin/logout", adminGuard(adminLogout))
	mux.HandleFunc("POST /admin/invitations", adminGuard(adminInvite))
	mux.HandleFunc("POST /admin/invitations/cancel", adminGuard(adminCancel))
	mux.HandleFunc("POST /admin/nodes/revoke", adminGuard(adminRevoke))
	return nil
}
func adminHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
}
func adminAudit(action, target string) {
	if _, err := db.Exec(`INSERT INTO admin_audit(created_at,action,target) VALUES(?,?,?)`, time.Now().Unix(), action, target); err != nil {
		log.Printf("admin audit: %v", err)
	}
}
func adminLoginPage(w http.ResponseWriter, r *http.Request) {
	adminHeaders(w)
	adminRender(w, "login", nil)
}
func adminForm(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Origin") != adminOrigin {
		http.Error(w, "Forbidden origin", 403)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", 400)
		return false
	}
	return true
}
func adminLogin(w http.ResponseWriter, r *http.Request) {
	adminHeaders(w)
	if !adminForm(w, r) {
		return
	}
	now := time.Now()
	adminMu.Lock()
	recent := adminAttempts[:0]
	for _, t := range adminAttempts {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	adminAttempts = recent
	if len(adminAttempts) >= 8 {
		adminMu.Unlock()
		w.Header().Set("Retry-After", "60")
		http.Error(w, "Try again later", 429)
		return
	}
	adminAttempts = append(adminAttempts, now)
	adminMu.Unlock()
	validPassword := bcrypt.CompareHashAndPassword([]byte(adminHash), []byte(r.PostForm.Get("password"))) == nil
	validUser := subtle.ConstantTimeCompare([]byte(adminUser), []byte(r.PostForm.Get("username"))) == 1
	if !validPassword || !validUser {
		adminAudit("login_failed", "")
		w.WriteHeader(401)
		adminRender(w, "login", "Invalid credentials")
		return
	}
	secret, err := generateSecret()
	if err != nil {
		http.Error(w, "Internal error", 500)
		return
	}
	csrf, err := generateSecret()
	if err != nil {
		http.Error(w, "Internal error", 500)
		return
	}
	adminMu.Lock()
	for k, s := range adminSessions {
		if now.After(s.Expires) {
			delete(adminSessions, k)
		}
	}
	if old, e := r.Cookie(adminCookie); e == nil {
		delete(adminSessions, hashSecret(old.Value))
	}
	adminSessions[hashSecret(secret)] = adminSession{csrf, now.Add(adminTTL)}
	adminMu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: secret, Path: "/admin/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(adminTTL.Seconds())})
	adminAudit("login", adminUser)
	http.Redirect(w, r, "/admin/", 303)
}
func adminGuard(next func(http.ResponseWriter, *http.Request, adminSession)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		adminHeaders(w)
		c, err := r.Cookie(adminCookie)
		if err != nil {
			http.Redirect(w, r, "/admin/login", 303)
			return
		}
		adminMu.Lock()
		s, ok := adminSessions[hashSecret(c.Value)]
		if ok && time.Now().After(s.Expires) {
			delete(adminSessions, hashSecret(c.Value))
			ok = false
		}
		adminMu.Unlock()
		if !ok {
			http.Redirect(w, r, "/admin/login", 303)
			return
		}
		if r.Method == "POST" {
			if !adminForm(w, r) {
				return
			}
			if subtle.ConstantTimeCompare([]byte(s.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
				http.Error(w, "Invalid CSRF", 403)
				return
			}
		}
		next(w, r, s)
	}
}
func adminLogout(w http.ResponseWriter, r *http.Request, s adminSession) {
	c, _ := r.Cookie(adminCookie)
	adminMu.Lock()
	delete(adminSessions, hashSecret(c.Value))
	adminMu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Path: "/admin/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	adminAudit("logout", adminUser)
	http.Redirect(w, r, "/admin/login", 303)
}

type adminNodeView struct {
	ID, Hostname, OS, Version, State string
	GPUs                             []adminGPUView
}
type adminGPUView struct {
	Name, Vendor, Backend string
	Total, Free           uint64
}
type adminInviteView struct {
	ID, Expires, State string
	Pending            bool
}
type adminPage struct {
	CSRF, Invitation, Version string
	Online, Offline, GPUs     int
	Total, Free               uint64
	Nodes                     []adminNodeView
	Invitations               []adminInviteView
}

func adminOverview(w http.ResponseWriter, r *http.Request, s adminSession) { adminShow(w, s, "") }
func adminShow(w http.ResponseWriter, s adminSession, invitation string) {
	nodes, err := loadNodes()
	if err != nil {
		http.Error(w, "Storage error", 500)
		return
	}
	p := adminPage{CSRF: s.CSRF, Invitation: invitation, Version: Version}
	for _, n := range nodes {
		v := adminNodeView{ID: n.ID, Hostname: n.Hostname, OS: n.OS, Version: n.Version, State: "Offline"}
		online := time.Since(n.LastSeen) <= NodeTimeout
		if online {
			p.Online++
			v.State = "Online"
			if !n.Available {
				v.State = "Paused"
			}
		} else {
			p.Offline++
		}
		for _, g := range n.GPUs {
			v.GPUs = append(v.GPUs, adminGPUView{g.Name, g.Vendor, g.Backend, g.VRAMTotalMB, g.VRAMFreeMB})
			if online && n.Available {
				p.GPUs++
				p.Total += g.VRAMTotalMB
				p.Free += g.VRAMFreeMB
			}
		}
		p.Nodes = append(p.Nodes, v)
	}
	rows, err := db.Query(`SELECT code_hash,expires_at,used_at IS NOT NULL FROM invitations ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		http.Error(w, "Storage error", 500)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var v adminInviteView
		var exp int64
		var used bool
		if err := rows.Scan(&v.ID, &exp, &used); err != nil {
			http.Error(w, "Storage error", 500)
			return
		}
		v.Expires = time.Unix(exp, 0).UTC().Format("2006-01-02 15:04 UTC")
		v.State = "Pending"
		v.Pending = !used && exp > time.Now().Unix()
		if used {
			v.State = "Used"
		} else if !v.Pending {
			v.State = "Expired"
		}
		p.Invitations = append(p.Invitations, v)
	}
	if rows.Err() != nil {
		http.Error(w, "Storage error", 500)
		return
	}
	adminRender(w, "overview", p)
}
func adminInvite(w http.ResponseWriter, r *http.Request, s adminSession) {
	code, err := generateSecret()
	if err != nil {
		http.Error(w, "Internal error", 500)
		return
	}
	now := time.Now()
	_, err = db.Exec(`INSERT INTO invitations(code_hash,created_at,expires_at) VALUES(?,?,?)`, hashSecret(code), now.Unix(), now.Add(24*time.Hour).Unix())
	if err != nil {
		http.Error(w, "Storage error", 500)
		return
	}
	adminAudit("invitation_created", hashSecret(code)[:12])
	adminShow(w, s, code)
}
func adminCancel(w http.ResponseWriter, r *http.Request, s adminSession) {
	id := r.PostForm.Get("id")
	if len(id) != 64 {
		http.Error(w, "Invalid ID", 400)
		return
	}
	res, err := db.Exec(`DELETE FROM invitations WHERE code_hash=? AND used_at IS NULL`, id)
	if err != nil {
		http.Error(w, "Storage error", 500)
		return
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		http.Error(w, "Not found", 404)
		return
	}
	adminAudit("invitation_cancelled", id[:12])
	http.Redirect(w, r, "/admin/", 303)
}
func adminRevoke(w http.ResponseWriter, r *http.Request, s adminSession) {
	id := strings.TrimSpace(r.PostForm.Get("id"))
	if id == "" || len(id) > 128 || r.PostForm.Get("confirm") != "yes" {
		http.Error(w, "Confirmation required", 400)
		return
	}
	res, err := db.Exec(`UPDATE nodes SET revoked=1 WHERE id=? AND revoked=0`, id)
	if err != nil {
		http.Error(w, "Storage error", 500)
		return
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		http.Error(w, "Not found", 404)
		return
	}
	adminAudit("node_revoked", id)
	http.Redirect(w, r, "/admin/", 303)
}

var adminTemplates = template.Must(template.New("admin").Parse(adminHTML))

func adminRender(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := adminTemplates.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("dashboard render: %v", err)
	}
}
