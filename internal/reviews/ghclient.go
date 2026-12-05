package reviews

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/claytoncasey01/conn/internal/gh"
	"github.com/claytoncasey01/conn/internal/ghbudget"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/repos"
)

// How many of each list one PR asks for.
const (
	RequestsFirst = 20
	ReviewsFirst  = 20
	ContextsFirst = 50
	// Page is how many PRs one search page asks for (GitHub's most).
	Page = 100
	// FetchBatch is the most PRs a read by number asks for in one call.
	FetchBatch = 50
	// SearchesPerQuery is the most searches that go into one query.
	SearchesPerQuery = 6
	messageUnits     = 300
	graphqlArgsFixed = 4
	repoVariables    = 2
)

// PRFragment is the fields of one PR, for both the searches and the reads by number.
const PRFragment = `fragment PrFields on PullRequest {
  number title url isDraft state createdAt updatedAt mergedAt closedAt baseRefName headRefOid
  author { login __typename }
  repository { nameWithOwner }
  reviewRequests(first: 20) { nodes { requestedReviewer { __typename ... on User { login } } } }
  latestReviews(first: 20) { nodes { author { login } state submittedAt commit { oid } } }
  commits(last: 1) { nodes { commit { statusCheckRollup { state contexts(first: 50) { nodes { ` +
	`__typename ... on CheckRun { name status conclusion } ` +
	`... on StatusContext { context state } ` +
	`} } } } } }
}`

const (
	textNotJSON       = "gh returned output that is not JSON"
	textNoData        = "gh returned no data"
	textNoLogin       = "gh did not report a login"
	textReviewsUnread = "GitHub's answer did not list the PR's reviews"
	textSearchFails   = "GitHub could not run the search"
	textSearchFail    = "GitHub could not run this search"
	diffMediaType     = "Accept: application/vnd.github.diff"
	typeNotFound      = "NOT_FOUND"
	typeRateLimited   = "RATE_LIMITED"
	ghAPI             = "api"
	maxReasonsShown   = 5
	maxMyReviews      = 20
)

var (
	errDiffUnsafe   = errors.New("the PR's repo, base or commit is not safe to read a diff of")
	errDiffTooLarge = errors.New("the PR's diff is too large to read")
)

var errPostRefused = errors.New("GitHub refused the review")

var errLookupUnsafe = errors.New("the PR or login is not safe to read reviews of")

var errPostUnsafe = errors.New("the PR's repo or number is not safe to post a review to")

// FailureError is a GitHub call that failed, in the words Conn shows.
type FailureError struct {
	Message string
}

// Error is the message.
func (f *FailureError) Error() string { return f.Message }

func failure(message string) error { return &FailureError{Message: message} }

type asIsError struct {
	err error
}

func (e *asIsError) Error() string { return e.err.Error() }

func (e *asIsError) Unwrap() error { return e.err }

func asIs(err error) error {
	if err == nil {
		return nil
	}

	return &asIsError{err: err}
}

// GhExec runs gh with these arguments (no shell) and answers what it printed.
type GhExec func(ctx context.Context, args []string) (string, error)

// Gh is the GraphQL source of the Reviews poll, and the REST reads it makes beside it.
type Gh struct {
	Exec     GhExec
	DiffRead GhExec
	Send     GhSend
}

// GhSend runs gh with these arguments and input on its stdin, and answers its output.
type GhSend func(ctx context.Context, args []string, input string) (string, error)

// PostReview posts post to PR number of repo as one review and answers its html_url.
func (g Gh) PostReview(ctx context.Context, repo string, number int64, post ReviewPost) (
	string, error,
) {
	if !all(repos.IsName(repo), safeNumber(number)) {
		return "", errPostUnsafe
	}

	if g.Send == nil {
		panic("reviews: Gh.PostReview called with no Send to run gh with")
	}

	path := "repos/" + repo + "/pulls/" + strconv.FormatInt(number, 10) + "/reviews"

	out, err := g.Send(ctx, []string{ghAPI, "--method", "POST", path, "--input", "-"},
		string(js.Marshal(reviewPayload(post))))
	if err != nil {
		return "", refusedBy(out, err)
	}

	return reviewURL(out), nil
}

type postError struct {
	message string
	err     error
}

func (e *postError) Error() string { return e.message }

func (e *postError) Unwrap() []error { return []error{e.err, errPostRefused} }

// A 5xx, timeout or dropped connection may still have posted the review, so it is no refusal.
func refusedBy(answer string, err error) error {
	parsed, parseErr := js.Parse([]byte(answer))
	if parseErr != nil {
		return asIs(err)
	}

	_, answered := text(memberOf(object(parsed), "message"))
	ghErr, fromGh := errors.AsType[*gh.Error](err)

	if !all(answered, fromGh) {
		return asIs(err)
	}

	if !ghErr.ClientError() {
		return asIs(err)
	}

	list, _ := memberOf(object(parsed), "errors").([]any)
	reasons := []string{}

	for _, item := range list[:min(len(list), maxReasonsShown)] {
		reason, isText := text(item)
		if !isText {
			reason, _ = text(memberOf(object(item), "message"))
		}

		if reason = js.Trim(reason); reason != "" {
			reasons = append(reasons, js.Slice(reason, messageUnits))
		}
	}

	message := err.Error()
	if len(reasons) > 0 {
		message += ": " + strings.Join(reasons, "; ")
	}

	return &postError{message: message, err: err}
}

func reviewPayload(post ReviewPost) *js.Object {
	payload := js.NewObject()
	payload.Set("commit_id", post.Commit)
	payload.Set("event", post.Event)
	payload.Set("body", post.Body)
	payload.Set("comments", post.Comments)

	return payload
}

func reviewURL(answer string) string {
	parsed, err := js.Parse([]byte(answer))
	if err != nil {
		return ""
	}

	url, _ := text(memberOf(object(parsed), "html_url"))

	return url
}

// Diff is the three-dot diff of repo from baseRef to commit, read through DiffRead.
func (g Gh) Diff(ctx context.Context, repo, baseRef, commit string) (string, error) {
	if !all(repos.IsName(repo), IsSafeRef(baseRef), commitShape.MatchString(commit)) {
		return "", errDiffUnsafe
	}

	if g.DiffRead == nil {
		panic("reviews: Gh.Diff called with no DiffRead to run gh with")
	}

	out, err := g.DiffRead(ctx, []string{
		ghAPI, "-H", diffMediaType, "repos/" + repo + "/compare/" + baseRef + "..." + commit,
	})

	ghErr, fromGh := errors.AsType[*gh.Error](err)
	if fromGh && ghErr.Overflowed {
		return "", errDiffTooLarge
	}

	if err != nil {
		return "", asIs(err)
	}

	if len(out) > MaxDiffBytes {
		return "", errDiffTooLarge
	}

	return out, nil
}

// Query is one search and the most PRs it reads.
type Query struct {
	Q     string
	Limit int
}

// SearchResult is what one search found.
type SearchResult struct {
	PRs    []*PR
	Capped bool
	Error  *string
}

// Login is the signed-in GitHub login.
func (g Gh) Login(ctx context.Context) (string, error) {
	out, err := g.Exec(ctx, []string{ghAPI, "user", "--jq", ".login"})
	if err != nil {
		return "", err
	}

	name := js.Trim(out)
	if name == "" {
		return "", failure(textNoLogin)
	}

	return name, nil
}

// Search runs several searches, each to at most its limit, SearchesPerQuery to a call.
func (g Gh) Search(
	ctx context.Context, queries []Query,
) ([]SearchResult, *ghbudget.RateInfo, error) {
	out := make([]SearchResult, len(queries))
	pending := make([]pendingSearch, 0, len(queries))

	for index, item := range queries {
		out[index] = SearchResult{PRs: []*PR{}, Capped: false, Error: nil}
		pending = append(pending, pendingSearch{
			index: index, q: item.Q, limit: max(1, item.Limit), seen: 0, after: nil,
		})
	}

	var rate *ghbudget.RateInfo

	maxRounds := 1
	for _, item := range pending {
		maxRounds = max(maxRounds, item.limit+1)
	}

	for rounds := 0; len(pending) > 0; rounds++ {
		if rounds >= maxRounds {
			for _, item := range pending {
				out[item.index].Capped = true
			}

			break
		}

		next, err := g.searchRound(ctx, pending, out, &rate)
		if err != nil {
			return nil, nil, err
		}

		pending = next
	}

	if len(out) > 0 {
		if everyFailed(out) {
			return nil, nil, failure(*out[0].Error)
		}
	}

	return out, rate, nil
}

// Fetch reads PRs by number, FetchBatch to a call; nil for one GitHub says is gone.
func (g Gh) Fetch(
	ctx context.Context, prs []KeyParts, onRate func(rate *ghbudget.RateInfo),
) (*js.Map[*PR], error) {
	got := js.NewMap[*PR]()

	var valid []KeyParts

	for _, pr := range prs {
		if all(repos.IsName(pr.Repo), safeNumber(pr.Number)) {
			valid = append(valid, pr)
		}
	}

	for at := 0; at < len(valid); at += FetchBatch {
		batch := valid[at:min(at+FetchBatch, len(valid))]

		err := g.fetchBatch(ctx, batch, got, onRate)
		if err != nil {
			return nil, err
		}
	}

	return got, nil
}

// PostedReview is one review I submitted on a PR, as the check after an unclear post reads it.
type PostedReview struct {
	Commit      string
	SubmittedAt float64
	URL         string
}

const myReviewsQuery = `query($o: String!, $n: String!, $k: Int!, $a: String!, $l: Int!) {
  repository(owner: $o, name: $n) { pullRequest(number: $k) {
    reviews(last: $l, author: $a) { nodes { url state submittedAt commit { oid } } }
  } }
}`

// MyReviews are the newest reviews, at most maxMyReviews, that login submitted.
func (g Gh) MyReviews(ctx context.Context, repo string, number int64, login string) (
	[]PostedReview, error,
) {
	if !all(repos.IsName(repo), safeNumber(number), login != "") {
		return nil, errLookupUnsafe
	}

	owner, name, _ := strings.Cut(repo, "/")
	strs := []variable{
		{name: "o", value: owner}, {name: "n", value: name}, {name: "a", value: login},
	}
	ints := []variable{
		{name: "k", value: strconv.FormatInt(number, 10)},
		{name: "l", value: strconv.Itoa(maxMyReviews)},
	}

	reply, err := g.graphql(ctx, myReviewsQuery, strs, ints)
	if err != nil {
		return nil, err
	}

	if len(reply.errors) > 0 {
		return nil, failure(textReviewsUnread + ": " + reply.errors[0].message)
	}

	pull := object(memberOf(object(memberOf(reply.data, "repository")), "pullRequest"))

	nodes, isList := memberOf(object(memberOf(pull, "reviews")), "nodes").([]any)
	if !isList {
		return nil, failure(textReviewsUnread)
	}

	return postedReviews(nodes[:min(len(nodes), maxMyReviews)]), nil
}

func postedReviews(nodes []any) []PostedReview {
	out := make([]PostedReview, 0, len(nodes))

	for _, item := range nodes {
		raw := object(item)
		state, _ := text(memberOf(raw, "state"))
		submittedAt := isoTime(memberOf(raw, "submittedAt"))

		if anyOf(raw == nil, state == reviewPending, math.IsNaN(submittedAt)) {
			continue
		}

		commit, _ := text(memberOf(object(memberOf(raw, "commit")), "oid"))
		url, _ := text(memberOf(raw, "url"))
		out = append(out, PostedReview{Commit: commit, SubmittedAt: submittedAt, URL: url})
	}

	return out
}

type variable struct {
	name  string
	value string
}

type answer struct {
	data   *js.Object
	errors []graphqlError
	rate   *ghbudget.RateInfo
}

type graphqlError struct {
	path, kind, message string
}

func (g Gh) graphql(ctx context.Context, query string, strs, ints []variable) (answer, error) {
	args := make([]string, 0, graphqlArgsFixed+2*len(strs)+2*len(ints))
	args = append(args, ghAPI, "graphql", "-f", "query="+query)

	for _, item := range strs {
		args = append(args, "-f", item.name+"="+item.value)
	}

	for _, item := range ints {
		args = append(args, "-F", item.name+"="+item.value)
	}

	out, failed := g.Exec(ctx, args)

	parsed, err := js.Parse([]byte(out))
	if err != nil {
		return answer{}, notAnswered(failed, textNotJSON)
	}

	errs := readErrors(parsed)
	rate := ghbudget.ParseRate(parsed)

	for _, item := range errs {
		if item.kind == typeRateLimited {
			return answer{}, limited(rate)
		}

		if ghbudget.RateLimitText.MatchString(item.message) {
			return answer{}, limited(rate)
		}
	}

	data := object(memberOf(object(parsed), "data"))
	if data == nil {
		fallback := textNoData

		if len(errs) > 0 {
			if errs[0].message != "" {
				fallback = errs[0].message
			}
		}

		return answer{}, notAnswered(failed, fallback)
	}

	return answer{data: data, errors: errs, rate: rate}, nil
}

func notAnswered(failed error, fallback string) error {
	if failed == nil {
		return failure(fallback)
	}

	if ghbudget.RateLimitText.MatchString(failed.Error()) {
		return &ghbudget.RateLimitError{ResetAt: nil}
	}

	return failed
}

func limited(rate *ghbudget.RateInfo) error {
	if rate == nil {
		return &ghbudget.RateLimitError{ResetAt: nil}
	}

	resetAt := rate.ResetAt

	return &ghbudget.RateLimitError{ResetAt: &resetAt}
}

func readErrors(parsed any) []graphqlError {
	list, _ := memberOf(object(parsed), "errors").([]any)
	out := make([]graphqlError, 0, len(list))

	for _, item := range list {
		raw := object(item)
		path := ""

		if steps, isList := memberOf(raw, "path").([]any); isList {
			if len(steps) > 0 {
				path, _ = steps[0].(string)
			}
		}

		kind, _ := memberOf(raw, "type").(string)
		message, _ := memberOf(raw, "message").(string)
		out = append(out, graphqlError{
			path: path, kind: kind, message: js.Slice(message, messageUnits),
		})
	}

	return out
}

func query(declarations, parts []string) string {
	return "query(" + strings.Join(declarations, ", ") +
		") {\nrateLimit { cost remaining resetAt }\n" + strings.Join(parts, "\n") + "\n}\n" +
		PRFragment
}

type pendingSearch struct {
	index int
	q     string
	limit int
	seen  int
	after *string
}

func everyFailed(results []SearchResult) bool {
	for _, result := range results {
		if result.Error == nil {
			return false
		}
	}

	return true
}

func (g Gh) searchRound(
	ctx context.Context, pending []pendingSearch, out []SearchResult, rate **ghbudget.RateInfo,
) ([]pendingSearch, error) {
	var next []pendingSearch

	for at := 0; at < len(pending); at += SearchesPerQuery {
		chunk := pending[at:min(at+SearchesPerQuery, len(pending))]

		more, err := g.searchChunk(ctx, chunk, out, rate)
		if err != nil {
			return nil, err
		}

		next = append(next, more...)
	}

	return next, nil
}

func (g Gh) searchChunk(
	ctx context.Context, chunk []pendingSearch, out []SearchResult, rate **ghbudget.RateInfo,
) ([]pendingSearch, error) {
	vars := make([]variable, 0, len(chunk))
	parts := make([]string, 0, len(chunk))
	decl := make([]string, 0, len(chunk))

	for index, item := range chunk {
		number := strconv.Itoa(index)
		vars = append(vars, variable{name: "q" + number, value: item.q})
		declared := "$q" + number + ": String!"
		after := ""

		if item.after != nil {
			vars = append(vars, variable{name: "a" + number, value: *item.after})
			declared += ", $a" + number + ": String!"
			after = ", after: $a" + number
		}

		first := strconv.Itoa(min(Page, item.limit-item.seen))
		parts = append(parts, "s"+number+": search(query: $q"+number+", type: ISSUE, first: "+
			first+after+") { issueCount pageInfo { hasNextPage endCursor } nodes { ...PrFields } }")
		decl = append(decl, declared)
	}

	got, err := g.graphql(ctx, query(decl, parts), vars, nil)
	if err != nil {
		if _, isLimit := errors.AsType[*ghbudget.RateLimitError](err); isLimit {
			return nil, err
		}

		why := js.Slice(firstLineOf(err.Error()), messageUnits)
		if why == "" {
			why = textSearchFails
		}

		for _, item := range chunk {
			out[item.index].Error = &why
		}

		return nil, nil
	}

	*rate = ghbudget.AddRate(*rate, got.rate)

	return readSearches(chunk, got, out), nil
}

func readSearches(chunk []pendingSearch, got answer, out []SearchResult) []pendingSearch {
	var next []pendingSearch

	for index, item := range chunk {
		name := "s" + strconv.Itoa(index)

		search := object(memberOf(got.data, name))
		if search == nil {
			why := textSearchFail

			if found := errorAt(got.errors, name, ""); found != nil {
				if found.message != "" {
					why = found.message
				}
			}

			out[item.index].Error = &why

			continue
		}

		nodes := nodesOf(search)
		for _, node := range nodes {
			if pr := ParsePRNode(node); pr != nil {
				out[item.index].PRs = append(out[item.index].PRs, pr)
			}
		}

		info := object(memberOf(search, "pageInfo"))
		cursor, hasCursor := memberOf(info, "endCursor").(string)
		more := memberOf(info, "hasNextPage") == true
		more = all(more, hasCursor)

		seen := item.seen + len(nodes)
		if all(more, seen < item.limit) {
			next = append(next, pendingSearch{
				index: item.index, q: item.q, limit: item.limit, seen: seen, after: &cursor,
			})

			continue
		}

		out[item.index].Capped = more
	}

	return next
}

func errorAt(errs []graphqlError, path, kind string) *graphqlError {
	for index := range errs {
		if errs[index].path != path {
			continue
		}

		if kind == "" {
			return &errs[index]
		}

		if errs[index].kind == kind {
			return &errs[index]
		}
	}

	return nil
}

func firstLineOf(text string) string {
	line, _, _ := strings.Cut(text, "\n")

	return line
}

func (g Gh) fetchBatch(
	ctx context.Context, batch []KeyParts, got *js.Map[*PR], onRate func(*ghbudget.RateInfo),
) error {
	strs := make([]variable, 0, repoVariables*len(batch))
	ints := make([]variable, 0, len(batch))
	parts := make([]string, 0, len(batch))
	decl := make([]string, 0, len(batch))

	for index, wanted := range batch {
		number := strconv.Itoa(index)
		owner, name, _ := strings.Cut(wanted.Repo, "/")
		strs = append(strs, variable{name: "o" + number, value: owner},
			variable{name: "n" + number, value: name})
		ints = append(ints, variable{
			name: "k" + number, value: strconv.FormatInt(wanted.Number, 10),
		})
		parts = append(parts, "p"+number+": repository(owner: $o"+number+", name: $n"+number+
			") { pullRequest(number: $k"+number+") { ...PrFields } }")
		decl = append(decl, "$o"+number+": String!, $n"+number+": String!, $k"+number+": Int!")
	}

	reply, err := g.graphql(ctx, query(decl, parts), strs, ints)
	if err != nil {
		return err
	}

	if reply.rate != nil {
		if onRate != nil {
			onRate(reply.rate)
		}
	}

	for index, wanted := range batch {
		name := "p" + strconv.Itoa(index)
		key := keyOf(wanted.Repo, wanted.Number)
		node := object(memberOf(object(memberOf(reply.data, name)), "pullRequest"))

		if node != nil {
			read := ParsePRNode(node)
			if read == nil {
				continue
			}

			if all(same(read.Repo, wanted.Repo), read.Number == wanted.Number) {
				got.Set(key, read)
			} else {
				got.Set(key, nil)
			}

			continue
		}

		if errorAt(reply.errors, name, typeNotFound) != nil {
			got.Set(key, nil)
		}
	}

	return nil
}
