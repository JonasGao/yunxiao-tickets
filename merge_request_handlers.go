package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

func (a *application) mergeRequests(w http.ResponseWriter, r *http.Request) {
	token := a.store.get().Token
	data := pageData{Screen: "merge-requests", Title: "合并请求", Configured: token != ""}
	if !data.Configured {
		render(w, http.StatusOK, data)
		return
	}
	query := r.URL.Query()
	selection, valid := parseMRSelection(query)
	data.MR.LookupID = strings.TrimSpace(query.Get("id"))
	if !valid {
		data.Error = "组织、仓库、状态、创建人或页码无效，请重新选择。"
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
	if !valid {
		render(w, http.StatusBadRequest, data)
		return
	}
	for _, org := range organizations {
		if org.ID == selection.org {
			data.OrgID = org.ID
			break
		}
	}
	if selection.org != "" && data.OrgID == "" {
		data.Error = "此组织不在令牌可访问的列表中，请重新选择。"
		render(w, http.StatusBadRequest, data)
		return
	}
	status := http.StatusOK
	if data.MR.LookupID != "" {
		location, lookupStatus, message := a.lookupMergeRequestID(ctx, token, selection, organizations, data.MR.LookupID)
		if location != "" {
			http.Redirect(w, r, location, http.StatusSeeOther)
			return
		}
		status = lookupStatus
		data.ErrorField = "mr-id"
		data.Error = message
	}
	if selection.org == "" {
		render(w, status, data)
		return
	}
	data.MR.Repositories, err = a.yx.codeupRepositories(ctx, token, selection.org)
	if err != nil {
		if status != http.StatusOK {
			render(w, status, data)
			return
		}
		status, message := codeupFailure(err, "代码仓库", false)
		data.Error = message
		render(w, status, data)
		return
	}
	if selection.repo == "" {
		render(w, status, data)
		return
	}
	for _, repo := range data.MR.Repositories {
		if repo.ID == selection.repo {
			data.MR.RepositoryID = repo.ID
			break
		}
	}
	if data.MR.RepositoryID == "" {
		if status != http.StatusOK {
			render(w, status, data)
			return
		}
		data.Error = "此仓库不在所选组织的列表中，请重新选择。"
		render(w, http.StatusBadRequest, data)
		return
	}
	data.MR.States = mrStates
	data.MR.State = selection.state
	data.MR.AuthorID = selection.author
	data.MR.Authors = mrAuthorOptions(nil, nil, selection)
	data.MR.Page = selection.page
	if status != http.StatusOK {
		render(w, status, data)
		return
	}
	requests, next, err := a.yx.codeupRequests(ctx, token, selection)
	var upstream upstreamError
	unknownAuthor := selection.author != "" && errors.As(err, &upstream) && upstream.Status == http.StatusNotFound
	if err != nil && !unknownAuthor {
		status, message := codeupFailure(err, "合并请求列表", false)
		data.Error = message
		render(w, status, data)
		return
	}
	authors, authorErr := a.yx.codeupAuthors(ctx, token, selection, requests, next)
	data.MR.Authors = mrAuthorOptions(authors, requests, selection)
	if authorErr != nil {
		data.MR.AuthorNotice = "暂未能读取全部创建人，可刷新重试。"
		if unknownAuthor {
			status, message := codeupFailure(err, "合并请求列表", false)
			data.Error = message
			render(w, status, data)
			return
		}
	}
	for _, request := range requests {
		if request.LocalID > 0 && strconv.FormatInt(request.ProjectID, 10) == selection.repo {
			data.MR.Requests = append(data.MR.Requests, mrSummary(request.codeupRequestInfo, request.State, displayTime(request.UpdatedAt), selection))
		}
	}
	if selection.page > 1 {
		previous := selection
		previous.page--
		data.MR.PreviousURL = previous.url("", "")
	}
	if next && selection.page < math.MaxInt32 {
		selection.page++
		data.MR.NextURL = selection.url("", "")
	}
	render(w, http.StatusOK, data)
}

func (a *application) lookupMergeRequestID(ctx context.Context, token string, selection mrSelection, organizations []organization, id string) (location string, status int, message string) {
	number := strings.TrimPrefix(id, "!")
	if number != id || numberSuffixPattern.MatchString(id) {
		localID, err := strconv.ParseInt(number, 10, 64)
		if !numberSuffixPattern.MatchString(number) || err != nil || localID <= 0 {
			return "", http.StatusBadRequest, "请输入有效的 MR 编号，例如 !123。"
		}
		if selection.repo == "" {
			return "", http.StatusBadRequest, "请先选择代码仓库，再按库内编号打开 MR。"
		}
		return selection.url("/"+strconv.FormatInt(localID, 10), ""), http.StatusSeeOther, ""
	}
	if !codeupIDPattern.MatchString(id) {
		return "", http.StatusBadRequest, "请输入 MR 编号或云效全局 ID。"
	}

	orgIDs := make([]string, 0, len(organizations))
	if selection.org != "" {
		orgIDs = append(orgIDs, selection.org)
	}
	for _, org := range organizations {
		if org.ID != selection.org && codeupIDPattern.MatchString(org.ID) {
			orgIDs = append(orgIDs, org.ID)
		}
	}
	var firstError error
	for _, orgID := range orgIDs {
		found, err := a.yx.codeupRequestByBizID(ctx, token, orgID, id)
		if err == nil {
			repoID := strconv.FormatInt(found.ProjectID, 10)
			if selection.org != orgID || selection.repo != repoID {
				selection = mrSelection{org: orgID, repo: repoID, page: 1}
			}
			return selection.url("/"+strconv.FormatInt(found.LocalID, 10), ""), http.StatusSeeOther, ""
		}
		if ctx.Err() != nil {
			firstError = ctx.Err()
			break
		}
		var upstream upstreamError
		if firstError == nil && (!errors.As(err, &upstream) || upstream.Status != http.StatusNotFound) {
			firstError = err
		}
	}
	if firstError != nil {
		status, message = codeupFailure(firstError, "合并请求", false)
		return "", status, message
	}
	return "", http.StatusNotFound, "在可访问的组织中找不到这个 MR，请核对全局 ID。"
}

func (a *application) mergeRequestDetail(w http.ResponseWriter, r *http.Request) {
	a.serveMergeRequest(w, r, "")
}

func (a *application) reviewMergeRequest(w http.ResponseWriter, r *http.Request) {
	a.serveMergeRequest(w, r, "review")
}

func (a *application) mergeSelectedRequest(w http.ResponseWriter, r *http.Request) {
	a.serveMergeRequest(w, r, "merge")
}

func (a *application) deleteMergeRequestBranch(w http.ResponseWriter, r *http.Request) {
	a.serveMergeRequest(w, r, "delete-branch")
}

func (a *application) resolveMergeRequestComment(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		return
	}
	selection, valid := parseMRSelection(r.URL.Query())
	number, commentID := r.PathValue("number"), r.PostForm.Get("comment")
	state := r.PostForm.Get("resolved")
	if !valid || selection.repo == "" || !positiveMRID(number) || !codeupIDPattern.MatchString(commentID) || (state != "true" && state != "false") {
		http.Error(w, "合并请求、评论或解决状态无效，请重新加载详情。", http.StatusBadRequest)
		return
	}
	token := a.store.get().Token
	if token == "" {
		http.Error(w, "请先配置云效个人访问令牌。", http.StatusConflict)
		return
	}
	resolved := state == "true"
	if err := a.yx.codeupResolveComment(r.Context(), token, selection, number, commentID, resolved); err != nil {
		status, message := codeupFailure(err, "更新评论状态", true)
		switch status {
		case http.StatusNotFound:
			message = "云效找不到此评论，请重新加载详情。"
		case http.StatusConflict:
			message = "云效拒绝更改此评论的状态，请刷新详情后重试。"
		}
		http.Error(w, message, status)
		return
	}
	if r.Header.Get("Accept") == "application/json" {
		response := struct {
			UnresolvedCount *int `json:"unresolvedCount"`
		}{}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if detail, err := a.yx.codeupRequestDetail(ctx, token, selection, number); err == nil {
			response.UnresolvedCount = &detail.UnresolvedComment
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
		return
	}
	result := "comment-unresolved"
	if resolved {
		result = "comment-resolved"
	}
	http.Redirect(w, r, selection.url("/"+number, result)+"#mr-discussion", http.StatusSeeOther)
}

func (a *application) serveMergeRequest(w http.ResponseWriter, r *http.Request, action string) {
	token := a.store.get().Token
	data := pageData{Screen: "merge-requests", Title: "合并请求", Configured: token != ""}
	selection, valid := parseMRSelection(r.URL.Query())
	number := r.PathValue("number")
	if !valid || selection.repo == "" || !positiveMRID(number) {
		data.MR.BackURL = mergeRequestsPath
		data.Error = "合并请求地址无效，请返回列表重新选择。"
		render(w, http.StatusBadRequest, data)
		return
	}
	data.MR.BackURL = selection.url("", "")
	if !data.Configured {
		render(w, http.StatusOK, data)
		return
	}
	if action != "" && !parseForm(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	detail, err := a.yx.codeupRequestDetail(ctx, token, selection, number)
	if err != nil {
		status, message := codeupFailure(err, "合并请求", false)
		data.Error = message
		render(w, status, data)
		return
	}
	data.MR.Detail = makeMergeRequestView(detail, selection, number)
	data.Title = data.MR.Detail.Title
	status := http.StatusOK
	if detail.Status == "MERGED" {
		var branchStatus int
		data.MR.Detail.Branch, branchStatus = a.mergeRequestBranch(ctx, token, selection, number, detail)
		if action == "delete-branch" && branchStatus != http.StatusOK {
			data.Error = data.MR.Detail.Branch.Message
			status = branchStatus
		}
	}
	if action == "" {
		switch r.URL.Query().Get("result") {
		case "passed":
			data.MR.Notice = "已提交通过评审。"
		case "rejected":
			data.MR.Notice = "已提交不通过的评审意见。"
		case "merged":
			if detail.Status == "MERGED" {
				data.MR.Notice = "合并完成。"
			}
		case "branch-deleted":
			if detail.Status == "MERGED" {
				data.MR.Notice = "已删除源分支。"
			}
		case "comment-resolved":
			data.MR.Notice = "评论已标记为已解决。"
		case "comment-unresolved":
			data.MR.Notice = "已取消评论的已解决状态。"
		}
	} else if status == http.StatusOK {
		var result string
		if action == "delete-branch" {
			status, data.Error = a.applyMergeRequestBranchDeletion(ctx, r, token, selection, detail, data.MR.Detail.Branch)
			if status == http.StatusSeeOther {
				result = "branch-deleted"
			}
		} else {
			status, data.Error, result = a.applyMergeRequestAction(ctx, r, token, selection, number, action, data.MR.Detail)
		}
		if result != "" {
			http.Redirect(w, r, selection.url("/"+number, result), http.StatusSeeOther)
			return
		}
	}
	var versionLoad sync.WaitGroup
	versionLoad.Go(func() {
		patches, err := a.yx.codeupPatchSets(ctx, token, selection, number)
		if err != nil {
			_, data.MR.Detail.VersionError = codeupFailure(err, "版本记录", false)
			return
		}
		data.MR.Detail.Versions = makeMRVersions(patches)
	})
	comments, err := a.yx.codeupComments(ctx, token, selection, number, nil)
	if err != nil {
		_, data.MR.Detail.CommentError = codeupFailure(err, "评论与回复", false)
	} else {
		resolveURL := selection.url("/"+number+"/resolve-comment", "")
		threads, missing := makeMRComments(comments, resolveURL)
		if len(missing) > 0 {
			if replies, err := a.yx.codeupComments(ctx, token, selection, number, missing); err == nil {
				threads, missing = makeMRComments(append(comments, replies...), resolveURL)
			}
		}
		data.MR.Detail.Comments = threads
		if len(missing) > 0 {
			data.MR.Detail.CommentError = "云效未返回部分回复的正文，可在云效查看完整讨论。"
		}
	}
	versionLoad.Wait()
	render(w, status, data)
}

func (a *application) applyMergeRequestAction(ctx context.Context, r *http.Request, token string, selection mrSelection, number, action string, detail *mergeRequestView) (status int, message, result string) {
	if !detail.Open {
		return http.StatusConflict, "此合并请求当前无法评审或合并。", ""
	}
	var err error
	operation := "提交评审"
	if action == "review" {
		var opinion string
		switch r.PostForm.Get("decision") {
		case "pass":
			opinion, result = "PASS", "passed"
		case "reject":
			opinion, result = "NOT_PASS", "rejected"
		default:
			return http.StatusBadRequest, "请选择通过或拒绝评审。", ""
		}
		err = a.yx.codeupReview(ctx, token, selection, number, opinion)
	} else {
		operation = "合并请求"
		if detail.MergeHint != "" {
			return http.StatusConflict, detail.MergeHint, ""
		}
		method := r.PostForm.Get("method")
		allowed := false
		for _, option := range mrMergeMethods {
			if option.Value == method {
				allowed = true
				break
			}
		}
		if !allowed {
			return http.StatusBadRequest, "请选择有效的合并方式。", ""
		}
		if method == "ff-only" && !detail.CanFastForward {
			return http.StatusConflict, detail.FastForwardStatus + " 请选择其他合并方式。", ""
		}
		removeSourceBranch := r.PostForm.Get("removeSourceBranch") == "true"
		err = a.yx.codeupMerge(ctx, token, selection, number, method, removeSourceBranch)
		result = "merged"
	}
	if err != nil {
		status, message = codeupFailure(err, operation, true)
		return status, message, ""
	}
	return http.StatusSeeOther, "", result
}

func codeupFailure(err error, resource string, action bool) (int, string) {
	var upstream upstreamError
	if errors.As(err, &upstream) {
		switch upstream.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			if action {
				return http.StatusForbidden, "云效拒绝了此操作，请检查令牌的「合并请求」读写权限和仓库权限。"
			}
			return http.StatusBadGateway, "无法读取" + resource + "，请检查令牌的代码管理权限。"
		case http.StatusNotFound:
			if action {
				return http.StatusNotFound, "云效找不到该合并请求，请重新加载详情。"
			}
			return http.StatusNotFound, "云效找不到对应的" + resource + "，请核对组织、仓库及访问权限。"
		case http.StatusTooManyRequests:
			return http.StatusServiceUnavailable, "云效暂时限制了请求，请稍后重试。"
		case http.StatusBadRequest, http.StatusConflict, http.StatusUnprocessableEntity:
			if action {
				return http.StatusConflict, "云效未接受此次操作。请重新加载详情，检查评审状态、合并检查和仓库规则。"
			}
		}
	}
	log.Printf("Codeup %s: %v", resource, err)
	status := http.StatusBadGateway
	if errors.Is(err, context.DeadlineExceeded) {
		status = http.StatusGatewayTimeout
	}
	if action {
		return status, "云效未确认操作结果，请重新加载详情确认后再操作。"
	}
	return status, "暂时无法读取" + resource + "，请稍后重试。"
}
