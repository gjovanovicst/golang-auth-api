package aitools

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/gjovanovicst/auth_api/docs"
	"github.com/google/uuid"
)

type docPage struct {
	Path  string
	Title string
	Body  string
}

type apiOperation struct {
	Method      string
	Path        string
	Summary     string
	Description string
	OperationID string
	Tags        []string
}

type docsIndex struct {
	pages      []docPage
	operations []apiOperation
	swagger    map[string]map[string]json.RawMessage
}

func loadDocs() (*docsIndex, error) {
	idx := &docsIndex{}
	err := fs.WalkDir(docs.Assets, "user", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".md") {
			return nil
		}
		body, err := fs.ReadFile(docs.Assets, p)
		if err != nil {
			return err
		}
		title := path.Base(p)
		for _, line := range strings.Split(string(body), "\n") {
			if strings.HasPrefix(line, "# ") {
				title = strings.TrimSpace(strings.TrimPrefix(line, "# "))
				break
			}
		}
		idx.pages = append(idx.pages, docPage{Path: p, Title: title, Body: string(body)})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load user docs: %w", err)
	}

	raw, err := fs.ReadFile(docs.Assets, "swagger.json")
	if err != nil {
		return nil, fmt.Errorf("load OpenAPI spec: %w", err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, fmt.Errorf("parse OpenAPI spec: %w", err)
	}
	idx.swagger = spec.Paths
	for p, methods := range spec.Paths {
		for method, rawOp := range methods {
			switch strings.ToLower(method) {
			case "get", "post", "put", "patch", "delete", "head", "options":
			default:
				continue
			}
			var op struct {
				Summary     string   `json:"summary"`
				Description string   `json:"description"`
				OperationID string   `json:"operationId"`
				Tags        []string `json:"tags"`
			}
			_ = json.Unmarshal(rawOp, &op)
			idx.operations = append(idx.operations, apiOperation{
				Method: strings.ToUpper(method), Path: p, Summary: op.Summary,
				Description: op.Description, OperationID: op.OperationID, Tags: op.Tags,
			})
		}
	}
	sort.Slice(idx.operations, func(i, j int) bool {
		if idx.operations[i].Path == idx.operations[j].Path {
			return idx.operations[i].Method < idx.operations[j].Method
		}
		return idx.operations[i].Path < idx.operations[j].Path
	})
	return idx, nil
}

func (r *Registry) registerDocsTools() {
	r.add("search_docs", "Search the user guide and OpenAPI operations for relevant documentation. Returns bounded snippets and canonical links. Use this before guessing about API, configuration, admin GUI or security behavior.", map[string]any{
		"query": stringProp("Search terms, for example \"rules and permissions\" or \"API key scopes\"."),
		"limit": intProp("Maximum number of results (default 8, max 20).", 1, 20),
	}, []string{"query"}, r.searchDocs)

	r.add("get_api_operation", "Fetch one OpenAPI operation by HTTP method and path. Returns summary, auth/security, parameters and response schemas. Use after search_docs when the operator asks about a specific endpoint.", map[string]any{
		"method": stringProp("HTTP method, e.g. GET or POST."),
		"path":   stringProp("Path template exactly as in the API, e.g. /admin/tenants."),
	}, []string{"method", "path"}, r.getAPIOperation)
}

func (r *Registry) searchDocs(_ context.Context, _, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if r.docsErr != nil {
		return nil, r.docsErr
	}
	terms := searchTerms(args.Query)
	if len(terms) == 0 {
		return nil, fmt.Errorf("query must not be empty")
	}
	limit := FormatLimit(args.Limit)
	if args.Limit == 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}
	type result struct {
		Kind    string `json:"kind"`
		Title   string `json:"title"`
		Method  string `json:"method,omitempty"`
		Path    string `json:"path"`
		Link    string `json:"link"`
		Snippet string `json:"snippet,omitempty"`
	}
	results := make([]result, 0, limit)
	type scored struct {
		score int
		item  result
	}
	scoredItems := make([]scored, 0)
	for _, p := range r.docs.pages {
		lower := strings.ToLower(p.Body)
		score := 0
		for _, term := range terms {
			score += strings.Count(lower, term)
		}
		if score == 0 {
			continue
		}
		snippet := snippetFor(p.Body, terms)
		scoredItems = append(scoredItems, scored{score: score, item: result{
			Kind: "docs", Title: p.Title, Path: p.Path,
			Link:    "https://github.com/gjovanovicst/golang-auth-api/blob/main/docs/" + p.Path,
			Snippet: snippet,
		}})
	}
	for _, op := range r.docs.operations {
		text := strings.ToLower(op.Method + " " + op.Path + " " + op.Summary + " " + op.Description + " " + strings.Join(op.Tags, " "))
		score := 0
		for _, term := range terms {
			score += strings.Count(text, term)
		}
		if score == 0 {
			continue
		}
		scoredItems = append(scoredItems, scored{score: score, item: result{
			Kind: "openapi", Title: strings.TrimSpace(op.Summary), Method: op.Method, Path: op.Path,
			Link: "https://github.com/gjovanovicst/golang-auth-api/blob/main/docs/swagger.json",
		}})
	}
	sort.SliceStable(scoredItems, func(i, j int) bool { return scoredItems[i].score > scoredItems[j].score })
	for i := 0; i < len(scoredItems) && len(results) < limit; i++ {
		results = append(results, scoredItems[i].item)
	}
	return results, nil
}

func searchTerms(query string) []string {
	fields := strings.Fields(strings.ToLower(query))
	seen := make(map[string]bool)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if len(f) < 2 || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

func snippetFor(body string, terms []string) string {
	lines := strings.Split(body, "\n")
	for _, line := range lines {
		lower := strings.ToLower(line)
		for _, term := range terms {
			if strings.Contains(lower, term) {
				line = strings.TrimSpace(line)
				if len(line) > 240 {
					line = line[:240] + "…"
				}
				return line
			}
		}
	}
	return ""
}

func (r *Registry) getAPIOperation(_ context.Context, _, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		Method string `json:"method"`
		Path   string `json:"path"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Method) == "" || strings.TrimSpace(args.Path) == "" {
		return nil, fmt.Errorf("method and path are required")
	}
	if r.docsErr != nil {
		return nil, r.docsErr
	}
	method := strings.ToLower(strings.TrimSpace(args.Method))
	switch method {
	case "get", "post", "put", "patch", "delete", "head", "options":
	default:
		return nil, fmt.Errorf("unsupported HTTP method")
	}
	p := strings.TrimSpace(args.Path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	methods, ok := r.docs.swagger[p]
	if !ok {
		return nil, fmt.Errorf("API operation not found")
	}
	rawOp, ok := methods[method]
	if !ok {
		return nil, fmt.Errorf("API operation not found")
	}
	var op struct {
		Summary     string                     `json:"summary"`
		Description string                     `json:"description"`
		OperationID string                     `json:"operationId"`
		Tags        []string                   `json:"tags"`
		Parameters  []json.RawMessage          `json:"parameters"`
		Responses   map[string]json.RawMessage `json:"responses"`
		Security    []map[string][]string      `json:"security"`
	}
	if err := json.Unmarshal(rawOp, &op); err != nil {
		return nil, fmt.Errorf("API operation could not be decoded")
	}
	return map[string]any{
		"method": strings.ToUpper(method), "path": p, "summary": op.Summary,
		"description": op.Description, "operation_id": op.OperationID, "tags": op.Tags,
		"parameters": op.Parameters, "responses": op.Responses, "security": op.Security,
		"link": "https://github.com/gjovanovicst/golang-auth-api/blob/main/docs/swagger.json",
	}, nil
}
