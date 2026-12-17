package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	yunxiaoEndpoint = "https://openapi-rdc.aliyuncs.com"
	pageSize        = 100
	maxPages        = 100
	maxResponseSize = 8 << 20
)

var (
	numberSuffixPattern = regexp.MustCompile(`^[0-9]+$`)

	errWorkItemNotFound = errors.New("work item not found")
	errAmbiguous        = errors.New("multiple exact matches")
)

type upstreamError struct {
	Status int
}

func (e upstreamError) Error() string {
	return fmt.Sprintf("Yunxiao returned HTTP %d", e.Status)
}

type yunxiaoClient struct {
	endpoint  string
	http      *http.Client
	mrAuthors mrAuthorCache
}

func newYunxiaoClient(endpoint string) *yunxiaoClient {
	return &yunxiaoClient{
		endpoint: endpoint,
		http: &http.Client{
			Timeout: 8 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

type organization struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c *yunxiaoClient) organizations(ctx context.Context, token string) ([]organization, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var organizations []organization
	seen := make(map[string]bool)
	for page := 1; page <= maxPages; page++ {
		var batch []organization
		query := url.Values{"page": {strconv.Itoa(page)}, "perPage": {strconv.Itoa(pageSize)}}
		headers, err := c.request(ctx, http.MethodGet, "/oapi/v1/platform/organizations?"+query.Encode(), token, nil, &batch)
		if err != nil {
			return nil, fmt.Errorf("list organizations: %w", err)
		}
		for _, org := range batch {
			if org.ID == "" || seen[org.ID] {
				continue
			}
			seen[org.ID] = true
			org.Name = firstNonEmpty(org.Name, org.ID)
			organizations = append(organizations, org)
		}
		if !hasNextPage(headers, len(batch), page) {
			return organizations, nil
		}
	}
	return nil, errors.New("organization list exceeded the page limit")
}

type project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Code string `json:"customCode"`
}

func (c *yunxiaoClient) projects(ctx context.Context, token, orgID string) ([]project, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	path := "/oapi/v1/projex/organizations/" + url.PathEscape(orgID) + "/projects:search"
	var projects []project
	seen := make(map[string]bool)
	for page := 1; page <= maxPages; page++ {
		var batch []project
		body := map[string]int{"page": page, "perPage": pageSize}
		headers, err := c.request(ctx, http.MethodPost, path, token, body, &batch)
		if err != nil {
			return nil, fmt.Errorf("list projects: %w", err)
		}
		for _, proj := range batch {
			if proj.ID == "" || seen[proj.ID] {
				continue
			}
			seen[proj.ID] = true
			proj.Name = firstNonEmpty(proj.Name, proj.Code, proj.ID)
			projects = append(projects, proj)
		}
		if !hasNextPage(headers, len(batch), page) {
			return projects, nil
		}
	}
	return nil, errors.New("project list exceeded the page limit")
}

type workItemMatch struct {
	ID           string `json:"id"`
	SerialNumber string `json:"serialNumber"`
}

func (c *yunxiaoClient) lookup(ctx context.Context, token, orgID, projectID, number string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	path := "/oapi/v1/projex/organizations/" + url.PathEscape(orgID)
	id, err := c.findWorkItem(ctx, path, token, projectID, number)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if _, err := c.request(ctx, http.MethodGet, path+"/workitems/"+url.PathEscape(id), token, nil, &raw); err != nil {
		return nil, fmt.Errorf("get work item: %w", err)
	}
	var match workItemMatch
	if err := json.Unmarshal(raw, &match); err != nil {
		return nil, fmt.Errorf("decode work item: %w", err)
	}
	if match.ID != id || !strings.EqualFold(match.SerialNumber, number) {
		return nil, errors.New("work item detail does not match the requested number")
	}
	return raw, nil
}

// relations loads the related work items for one relationship type.
func (c *yunxiaoClient) relations(ctx context.Context, token, orgID, itemID, relationType string) relationView {
	path := "/oapi/v1/projex/organizations/" + url.PathEscape(orgID) + "/workitems/"
	var records []struct {
		ResourceID   string `json:"resourceId"`
		ResourceType string `json:"resourceType"`
	}
	query := url.Values{"relationType": {relationType}}
	if _, err := c.request(ctx, http.MethodGet, path+url.PathEscape(itemID)+"/relationRecords?"+query.Encode(), token, nil, &records); err != nil {
		status, message := lookupFailure(err)
		if status == http.StatusBadGateway {
			message = "无法读取关联记录，请检查「工作项相关项」只读权限或稍后重试。"
		}
		return relationView{Error: message}
	}

	var result relationView
	seen := make(map[string]bool)
	for _, record := range records {
		// The API returns category names (Req, Task, Bug) as well as WORKITEM.
		switch strings.ToUpper(record.ResourceType) {
		case "WORKITEM", "REQ", "TASK", "BUG":
		default:
			continue
		}
		if record.ResourceID == "" || seen[record.ResourceID] {
			continue
		}
		seen[record.ResourceID] = true
		result.Items = append(result.Items, relatedTicket{ID: record.ResourceID, Title: "工作项详情暂不可用"})
	}
	// Bound concurrent detail requests while preserving the API's list order.
	var wg sync.WaitGroup
	for worker := 0; worker < min(4, len(result.Items)); worker++ {
		wg.Go(func() {
			for i := worker; i < len(result.Items); i += min(4, len(result.Items)) {
				if ctx.Err() != nil {
					return
				}
				item := &result.Items[i]
				var detail workItemDetail
				if _, err := c.request(ctx, http.MethodGet, path+url.PathEscape(item.ID), token, nil, &detail); err != nil {
					continue
				}
				item.Number = detail.SerialNumber
				item.Title = firstNonEmpty(detail.Subject, detail.SerialNumber, item.ID)
				item.Status = firstNonEmpty(detail.Status.DisplayName, detail.Status.Name)
				item.Assignee = detail.AssignedTo.Name
			}
		})
	}
	wg.Wait()
	return result
}

func (c *yunxiaoClient) findWorkItem(ctx context.Context, path, token, projectID, number string) (string, error) {
	condition := map[string]any{
		"fieldIdentifier": "serialNumber",
		"operator":        "CONTAINS",
		"value":           []string{number},
		"toValue":         nil,
		"className":       "string",
		"format":          "input",
	}
	encoded, err := json.Marshal(map[string]any{"conditionGroups": [][]any{{condition}}})
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"category": "Req,Task,Bug", "spaceId": projectID, "perPage": pageSize, "conditions": string(encoded),
	}
	var match string
	for page := 1; page <= maxPages; page++ {
		body["page"] = page
		var items []workItemMatch
		headers, err := c.request(ctx, http.MethodPost, path+"/workitems:search", token, body, &items)
		if err != nil {
			return "", fmt.Errorf("search work items: %w", err)
		}
		for _, item := range items {
			if !strings.EqualFold(item.SerialNumber, number) {
				continue
			}
			if item.ID == "" {
				return "", errors.New("matching work item has no ID")
			}
			if match != "" && match != item.ID {
				return "", errAmbiguous
			}
			match = item.ID
		}
		if !hasNextPage(headers, len(items), page) {
			if match == "" {
				return "", errWorkItemNotFound
			}
			return match, nil
		}
	}
	return "", errors.New("work item search exceeded the page limit")
}

func hasNextPage(headers http.Header, count, page int) bool {
	if count == 0 {
		return false
	}
	// Yunxiao can report a next page even after the last page.
	if total, err := strconv.Atoi(headers.Get("x-total-pages")); err == nil && total >= 0 {
		return page < total
	}
	if value := headers.Get("x-next-page"); value != "" {
		if next, err := strconv.Atoi(value); err == nil {
			return next > page
		}
	}
	return count == pageSize
}

func (c *yunxiaoClient) request(ctx context.Context, method, path, token string, body any, out any) (http.Header, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-yunxiao-token", token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, upstreamError{Status: resp.StatusCode}
	}
	if out == nil {
		return resp.Header, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxResponseSize {
		return nil, errors.New("Yunxiao response is too large")
	}
	if err := json.Unmarshal(data, out); err != nil {
		return nil, fmt.Errorf("decode Yunxiao response: %w", err)
	}
	return resp.Header, nil
}
