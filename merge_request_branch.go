package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

func mergeRequestBranchPath(org string, detail codeupRequestDetail) string {
	return codeupOrgPath(org) + "/repositories/" + strconv.FormatInt(detail.SourceProjectID, 10) +
		"/branches/" + url.PathEscape(detail.SourceBranch)
}

func (a *application) mergeRequestBranch(ctx context.Context, token string, selection mrSelection, number string, detail codeupRequestDetail) (*mergeRequestBranchView, int) {
	view := &mergeRequestBranchView{}
	if detail.SourceProjectID <= 0 || detail.SourceBranch == "" || detail.SourceBranch == "." || detail.SourceBranch == ".." {
		view.Message = "云效未提供可删除的源仓库和分支。"
		return view, http.StatusConflict
	}
	view.Repository = "仓库 #" + strconv.FormatInt(detail.SourceProjectID, 10)
	targetID := detail.TargetProjectID
	if targetID == 0 {
		targetID = detail.ProjectID
	}
	if detail.SourceProjectID == targetID {
		view.Repository = firstNonEmpty(detail.RepositoryName, view.Repository)
		if detail.SourceBranch == detail.TargetBranch {
			view.Message = "源分支与目标分支相同。"
			return view, http.StatusConflict
		}
	}
	branch, err := a.yx.codeupBranch(ctx, token, mergeRequestBranchPath(selection.org, detail))
	if err != nil {
		status, message := mergeRequestBranchFailure(err, false)
		view.Message = message
		return view, status
	}
	switch {
	case branch.Name != detail.SourceBranch || branch.Commit.ID == "":
		view.Message = "云效返回的源分支信息不完整。"
		return view, http.StatusBadGateway
	case branch.DefaultBranch:
		view.Message = "源分支是仓库的默认分支，无法在这里删除。"
		return view, http.StatusConflict
	case branch.Protected:
		view.Message = "源分支受保护，无法在这里删除。"
		return view, http.StatusConflict
	}
	view.Head = branch.Commit.ID
	view.DeleteURL = selection.url("/"+number+"/delete-branch", "")
	return view, http.StatusOK
}

func (a *application) applyMergeRequestBranchDeletion(ctx context.Context, r *http.Request, token string, selection mrSelection, detail codeupRequestDetail, branch *mergeRequestBranchView) (int, string) {
	if branch == nil || branch.DeleteURL == "" {
		return http.StatusConflict, "只有已合并的 MR 才能在这里删除源分支。"
	}
	if r.PostForm.Get("head") != branch.Head {
		return http.StatusConflict, "源分支的提交已变化，请核对后重新确认删除。"
	}
	if err := a.yx.codeupDeleteBranch(ctx, token, mergeRequestBranchPath(selection.org, detail)); err != nil {
		return mergeRequestBranchFailure(err, true)
	}
	return http.StatusSeeOther, ""
}

func mergeRequestBranchFailure(err error, deleting bool) (int, string) {
	var upstream upstreamError
	if errors.As(err, &upstream) {
		switch upstream.Status {
		case http.StatusNotFound:
			return http.StatusNotFound, "云效未找到源分支，分支可能已删除。"
		case http.StatusUnauthorized, http.StatusForbidden:
			if deleting {
				return http.StatusForbidden, "云效拒绝删除，请检查令牌的「代码管理 → 分支」读写权限及源仓库权限。"
			}
			return http.StatusBadGateway, "无法读取源分支，请检查令牌的「代码管理 → 分支」读取权限及源仓库权限。"
		case http.StatusBadRequest, http.StatusConflict, http.StatusUnprocessableEntity:
			if deleting {
				return http.StatusConflict, "云效未接受删除请求，请重新加载详情并核对源分支状态。"
			}
		}
	}
	return codeupFailure(err, "源分支", deleting)
}
