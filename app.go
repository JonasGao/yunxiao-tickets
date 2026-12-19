package main

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"html/template"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

//go:embed web/*.html web/*.css web/*.js
var web embed.FS

var pages = template.Must(template.ParseFS(web, "web/*.html"))

type application struct {
	auth  *authState
	store *settingsStore
	yx    *yunxiaoClient
}

type pageData struct {
	Screen        string
	Title         string
	OrgID         string
	Organizations []organization
	Projects      []project
	Project       project
	Configured    bool
	Number        string
	Error         string
	ErrorField    string
	Ticket        *ticketView
	MR            mergeRequestsPage
}

func newApplication(password string, secure bool, store *settingsStore, yx *yunxiaoClient) *application {
	return &application{auth: newAuth(password, secure), store: store, yx: yx}
}

func (a *application) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.requireLogin(a.search))
	mux.HandleFunc("GET /merge-requests", a.requireLogin(a.mergeRequests))
	mux.HandleFunc("GET /merge-requests/{number}", a.requireLogin(a.mergeRequestDetail))
	mux.HandleFunc("POST /merge-requests/{number}/review", a.requireLogin(a.reviewMergeRequest))
	mux.HandleFunc("POST /merge-requests/{number}/merge", a.requireLogin(a.mergeSelectedRequest))
	mux.HandleFunc("POST /merge-requests/{number}/delete-branch", a.requireLogin(a.deleteMergeRequestBranch))
	mux.HandleFunc("POST /merge-requests/{number}/resolve-comment", a.requireLogin(a.resolveMergeRequestComment))
	mux.HandleFunc("GET /login", a.loginPage)
	mux.HandleFunc("POST /login", a.login)
	mux.HandleFunc("POST /logout", a.requireLogin(a.logout))
	mux.HandleFunc("GET /settings", a.requireLogin(a.settingsPage))
	mux.HandleFunc("POST /settings", a.requireLogin(a.saveSettings))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("ok\n"))
	})
	for _, asset := range []string{"style.css", "app.js"} {
		mux.HandleFunc("GET /assets/"+asset, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, web, "web/"+asset)
		})
	}
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		// HTTP on a LAN can omit Sec-Fetch-Site. Preserve Origin on same-origin form posts.
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		protected.ServeHTTP(w, r)
	})
}

func (a *application) requireLogin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.auth.hasSession(r) {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func render(w http.ResponseWriter, status int, data pageData) {
	var body bytes.Buffer
	if err := pages.ExecuteTemplate(&body, "layout", data); err != nil {
		log.Printf("render page: %v", err)
		http.Error(w, "页面加载失败", http.StatusInternalServerError)
		return
	}
	if data.MR.Detail != nil {
		h := w.Header()
		h.Set("Content-Security-Policy", h.Get("Content-Security-Policy")+"; connect-src 'self'")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(body.Bytes())
}

func parseForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "表单内容无效", http.StatusBadRequest)
		return false
	}
	return true
}

func (a *application) loginPage(w http.ResponseWriter, r *http.Request) {
	if a.auth.hasSession(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	render(w, http.StatusOK, pageData{Screen: "login", Title: "登录"})
}

func (a *application) login(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		return
	}
	data := pageData{Screen: "login", Title: "登录"}
	allowed, throttled := a.auth.loginAllowed(r, r.PostForm.Get("password"))
	if throttled {
		w.Header().Set("Retry-After", "60")
		data.Error = "登录尝试过于频繁，请稍后再试。"
		render(w, http.StatusTooManyRequests, data)
		return
	}
	if !allowed {
		data.Error = "访问密码有误。"
		render(w, http.StatusUnauthorized, data)
		return
	}
	a.auth.setSession(w, r)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *application) logout(w http.ResponseWriter, r *http.Request) {
	a.auth.clearSession(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (a *application) settingsPage(w http.ResponseWriter, r *http.Request) {
	render(w, http.StatusOK, pageData{
		Screen: "settings", Title: "云效设置", Configured: a.store.get().Token != "",
	})
}

func (a *application) saveSettings(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		return
	}
	token := strings.TrimSpace(r.PostForm.Get("token"))
	data := pageData{Screen: "settings", Title: "云效设置", Configured: a.store.get().Token != ""}
	if token == "" && data.Configured {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if !validToken(token) {
		data.Error = "请输入个人访问令牌，最长 1024 个字符，且不能包含空格。"
		data.ErrorField = "token"
		render(w, http.StatusBadRequest, data)
		return
	}
	if _, err := a.yx.organizations(r.Context(), token); err != nil {
		status, message := organizationFailure(err)
		data.Error = message
		render(w, status, data)
		return
	}
	if err := a.store.save(token); err != nil {
		log.Printf("save settings: %v", err)
		data.Error = "配置保存失败，请检查服务的数据目录是否可写。"
		render(w, http.StatusInternalServerError, data)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *application) search(w http.ResponseWriter, r *http.Request) {
	token := a.store.get().Token
	data := pageData{Screen: "search", Title: "工作项查询", Configured: token != ""}
	if !data.Configured {
		render(w, http.StatusOK, data)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	organizations, err := a.yx.organizations(ctx, token)
	if err != nil {
		status, message := organizationFailure(err)
		data.Error = message
		render(w, status, data)
		return
	}
	data.Organizations = organizations
	query := r.URL.Query()
	if orgID := query.Get("org"); orgID != "" {
		for _, org := range organizations {
			if org.ID == orgID {
				data.OrgID = org.ID
				break
			}
		}
		if data.OrgID == "" {
			data.Error = "此组织不在令牌可访问的列表中，请重新选择。"
			render(w, http.StatusBadRequest, data)
			return
		}
	}
	if data.OrgID == "" {
		render(w, http.StatusOK, data)
		return
	}

	data.Projects, err = a.yx.projects(ctx, token, data.OrgID)
	if err != nil {
		status, _ := lookupFailure(err)
		log.Printf("load Yunxiao projects: %v", err)
		data.Error = "无法读取项目列表，请检查令牌的「项目」只读权限，或稍后重试。"
		if status == http.StatusGatewayTimeout {
			data.Error = "读取云效项目列表超时，请重试。"
		}
		render(w, status, data)
		return
	}
	if projectID := query.Get("project"); projectID != "" {
		for _, proj := range data.Projects {
			if proj.ID == projectID {
				data.Project = proj
				break
			}
		}
		if data.Project.ID == "" {
			data.Error = "此项目不在所选组织的项目列表中，请重新选择。"
			render(w, http.StatusBadRequest, data)
			return
		}
	}
	if data.Project.Code == "" || !query.Has("number") {
		render(w, http.StatusOK, data)
		return
	}

	data.Number = strings.TrimSpace(query.Get("number"))
	prefix, suffix := "", data.Number
	separator := strings.LastIndexByte(data.Number, '-')
	if separator >= 0 {
		prefix, suffix = data.Number[:separator], data.Number[separator+1:]
	}
	switch {
	case len(data.Number) > 128 || !numberSuffixPattern.MatchString(suffix) || separator == 0:
		data.Error = "请输入数字编号，或包含当前项目前缀的完整编号。"
	case separator > 0 && !strings.EqualFold(prefix, data.Project.Code):
		data.Error = "编号前缀与当前项目不符。请输入数字编号，或切换到该编号所属的项目。"
	}
	if data.Error != "" {
		data.ErrorField = "number"
		render(w, http.StatusBadRequest, data)
		return
	}

	number := data.Project.Code + "-" + suffix
	raw, err := a.yx.lookup(ctx, token, data.OrgID, data.Project.ID, number)
	if err == nil {
		data.Ticket, err = makeTicketView(raw)
	}
	if err != nil {
		status, message := lookupFailure(err)
		if status >= 500 {
			log.Printf("query Yunxiao: %v", err)
		}
		data.Error = message
		render(w, status, data)
		return
	}
	relationsCtx, cancelRelations := context.WithTimeout(ctx, 8*time.Second)
	defer cancelRelations()
	var wg sync.WaitGroup
	wg.Go(func() {
		data.Ticket.Associated = a.yx.relations(relationsCtx, token, data.OrgID, data.Ticket.ID, "ASSOCIATED")
	})
	wg.Go(func() {
		data.Ticket.Children = a.yx.relations(relationsCtx, token, data.OrgID, data.Ticket.ID, "SUB")
	})
	wg.Wait()
	render(w, http.StatusOK, data)
}

func organizationFailure(err error) (int, string) {
	var upstream upstreamError
	if errors.As(err, &upstream) && (upstream.Status == http.StatusUnauthorized || upstream.Status == http.StatusForbidden) {
		return http.StatusBadGateway, "无法读取组织列表，请检查令牌是否有效，以及是否具有「组织管理 → 组织」只读权限。"
	}
	status, _ := lookupFailure(err)
	log.Printf("load Yunxiao organizations: %v", err)
	return status, "暂时无法读取云效组织列表，请稍后重试。"
}

func lookupFailure(err error) (int, string) {
	switch {
	case errors.Is(err, errWorkItemNotFound):
		return http.StatusNotFound, "在当前项目找不到这个工作项，请核对编号。"
	case errors.Is(err, errAmbiguous):
		return http.StatusConflict, "云效返回了多条匹配记录，请核对项目和编号。"
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "云效响应超时，请稍后重试。"
	}
	var upstream upstreamError
	if errors.As(err, &upstream) {
		switch upstream.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return http.StatusBadGateway, "云效拒绝了请求，请在云效设置中核对令牌及其读取权限。"
		case http.StatusNotFound:
			return http.StatusNotFound, "云效找不到请求的资源，请核对所选组织、访问权限和工作项编号。"
		case http.StatusTooManyRequests:
			return http.StatusServiceUnavailable, "云效暂时限制了请求，请稍后重试。"
		}
	}
	return http.StatusBadGateway, "暂时无法读取云效数据，请稍后重试。"
}
