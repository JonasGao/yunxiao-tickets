package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type codeupUser struct {
	Name     string `json:"name"`
	Username string `json:"username"`
	UserID   string `json:"userId"`
}

func (u codeupUser) displayName() string {
	return firstNonEmpty(u.Name, u.Username, u.UserID)
}

type codeupReviewer struct {
	codeupUser
	HasReviewed bool   `json:"hasReviewed"`
	Opinion     string `json:"reviewOpinionStatus"`
}

type codeupRepository struct {
	ID   string
	Name string
	Path string
}

type codeupRequestInfo struct {
	LocalID      int64      `json:"localId"`
	ProjectID    int64      `json:"projectId"`
	Title        string     `json:"title"`
	Author       codeupUser `json:"author"`
	SourceBranch string     `json:"sourceBranch"`
	TargetBranch string     `json:"targetBranch"`
}

type codeupRequestSummary struct {
	codeupRequestInfo
	State     string          `json:"state"`
	UpdatedAt json.RawMessage `json:"updatedAt"`
}

type codeupRequestDetail struct {
	codeupRequestInfo
	Status            string           `json:"status"`
	SourceProjectID   int64            `json:"sourceProjectId"`
	TargetProjectID   int64            `json:"targetProjectId"`
	Description       string           `json:"description"`
	WebURL            string           `json:"webUrl"`
	RepositoryName    string           `json:"targetProjectNameWithNamespace"`
	Created           json.RawMessage  `json:"createTime"`
	Updated           json.RawMessage  `json:"updateTime"`
	Reviewers         []codeupReviewer `json:"reviewers"`
	ConflictStatus    string           `json:"conflictCheckStatus"`
	RequirementsPass  *bool            `json:"allRequirementsPass"`
	FastForward       *bool            `json:"supportMergeFastForwardOnly"`
	MergedRevision    string           `json:"mergedRevision"`
	UnresolvedComment int              `json:"unResolvedCommentCount"`
}

type codeupPatchSet struct {
	Number   int64           `json:"versionNo"`
	Name     string          `json:"patchSetName"`
	Type     string          `json:"relatedMergeItemType"`
	ShortID  string          `json:"shortId"`
	CommitID string          `json:"commitId"`
	Created  json.RawMessage `json:"createTime"`
}

type codeupBranch struct {
	Name          string `json:"name"`
	DefaultBranch bool   `json:"defaultBranch"`
	Protected     bool   `json:"protected"`
	Commit        struct {
		ID string `json:"id"`
	} `json:"commit"`
}

func (c *yunxiaoClient) codeupBranch(ctx context.Context, token, path string) (codeupBranch, error) {
	var branch codeupBranch
	_, err := c.request(ctx, http.MethodGet, path, token, nil, &branch)
	return branch, err
}

func (c *yunxiaoClient) codeupDeleteBranch(ctx context.Context, token, path string) error {
	_, err := c.request(ctx, http.MethodDelete, path, token, nil, nil)
	return err
}

func codeupOrgPath(org string) string {
	return "/oapi/v1/codeup/organizations/" + url.PathEscape(org)
}

func codeupMRPath(selection mrSelection, number string) string {
	return codeupOrgPath(selection.org) + "/repositories/" + url.PathEscape(selection.repo) + "/changeRequests/" + url.PathEscape(number)
}

func (c *yunxiaoClient) codeupRepositories(ctx context.Context, token, org string) ([]codeupRepository, error) {
	path := codeupOrgPath(org) + "/repositories"
	seen := make(map[string]bool)
	var repositories []codeupRepository
	for page := 1; page <= maxPages; page++ {
		query := url.Values{"page": {strconv.Itoa(page)}, "perPage": {strconv.Itoa(pageSize)}}
		var batch []struct {
			ID                json.Number `json:"id"`
			Name              string      `json:"name"`
			NameWithNamespace string      `json:"nameWithNamespace"`
			PathWithNamespace string      `json:"pathWithNamespace"`
		}
		headers, err := c.request(ctx, http.MethodGet, path+"?"+query.Encode(), token, nil, &batch)
		if err != nil {
			return nil, err
		}
		for _, record := range batch {
			id := record.ID.String()
			if !positiveMRID(id) || seen[id] {
				continue
			}
			seen[id] = true
			name := firstNonEmpty(record.NameWithNamespace, record.PathWithNamespace, record.Name, id)
			repositories = append(repositories, codeupRepository{ID: id, Name: name, Path: record.PathWithNamespace})
		}
		if !hasNextPage(headers, len(batch), page) {
			slices.SortStableFunc(repositories, func(a, b codeupRepository) int {
				return strings.Compare(a.Name, b.Name)
			})
			return repositories, nil
		}
	}
	return nil, errors.New("Codeup repository list exceeded the page limit")
}

func (c *yunxiaoClient) codeupRequests(ctx context.Context, token string, selection mrSelection) ([]codeupRequestSummary, bool, error) {
	query := url.Values{
		"projectIds": {selection.repo},
		"page":       {strconv.Itoa(selection.page)},
		"perPage":    {strconv.Itoa(pageSize)},
	}
	if selection.state != "" {
		query.Set("state", selection.state)
	}
	if selection.author != "" {
		query.Set("authorIds", selection.author)
	}
	var requests []codeupRequestSummary
	headers, err := c.request(ctx, http.MethodGet, codeupOrgPath(selection.org)+"/changeRequests?"+query.Encode(), token, nil, &requests)
	return requests, hasNextPage(headers, len(requests), selection.page), err
}

func (c *yunxiaoClient) codeupRequestDetail(ctx context.Context, token string, selection mrSelection, number string) (codeupRequestDetail, error) {
	var detail codeupRequestDetail
	_, err := c.request(ctx, http.MethodGet, codeupMRPath(selection, number), token, nil, &detail)
	if err == nil && (strconv.FormatInt(detail.LocalID, 10) != number || strconv.FormatInt(detail.ProjectID, 10) != selection.repo) {
		err = errors.New("Codeup detail does not match the requested merge request")
	}
	return detail, err
}

func (c *yunxiaoClient) codeupPatchSets(ctx context.Context, token string, selection mrSelection, number string) ([]codeupPatchSet, error) {
	var patches []codeupPatchSet
	_, err := c.request(ctx, http.MethodGet, codeupMRPath(selection, number)+"/diffs/patches", token, nil, &patches)
	return patches, err
}

func (c *yunxiaoClient) codeupRequestByBizID(ctx context.Context, token, org, id string) (codeupRequestInfo, error) {
	var detail codeupRequestInfo
	path := codeupOrgPath(org) + "/changeRequests/" + url.PathEscape(id)
	_, err := c.request(ctx, http.MethodGet, path, token, nil, &detail)
	if err == nil && (detail.ProjectID <= 0 || detail.LocalID <= 0) {
		err = errors.New("Codeup detail returned no repository ID or merge request number")
	}
	return detail, err
}

var errCodeupActionUnconfirmed = errors.New("Codeup did not confirm the operation")

func (c *yunxiaoClient) codeupReview(ctx context.Context, token string, selection mrSelection, number, opinion string) error {
	var response struct {
		Result bool `json:"result"`
	}
	body := map[string]string{"reviewOpinion": opinion}
	if _, err := c.request(ctx, http.MethodPost, codeupMRPath(selection, number)+"/review", token, body, &response); err != nil {
		return err
	}
	if !response.Result {
		return errCodeupActionUnconfirmed
	}
	return nil
}

func (c *yunxiaoClient) codeupMerge(ctx context.Context, token string, selection mrSelection, number, method string, removeSourceBranch bool) error {
	var response codeupRequestDetail
	body := struct {
		Method             string `json:"mergeType"`
		RemoveSourceBranch bool   `json:"removeSourceBranch"`
	}{Method: method, RemoveSourceBranch: removeSourceBranch}
	if _, err := c.request(ctx, http.MethodPost, codeupMRPath(selection, number)+"/merge", token, body, &response); err != nil {
		return err
	}
	if response.Status != "MERGED" || strconv.FormatInt(response.LocalID, 10) != number || strconv.FormatInt(response.ProjectID, 10) != selection.repo {
		return errCodeupActionUnconfirmed
	}
	return nil
}
