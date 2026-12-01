package gh

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// PersonPR is a pull request in what a person did: one they opened, or one
// they reviewed (with their last review).
type PersonPR struct {
	Repo      string
	Number    int
	Title     string
	URL       string
	State     string // OPEN, MERGED or CLOSED
	Draft     bool
	Branch    string
	Author    string
	CreatedAt time.Time
	UpdatedAt time.Time
	MergedAt  time.Time
	ClosedAt  time.Time
	// Review is the person's last review of it, "" for a pull request they opened.
	Review   string // APPROVED, CHANGES_REQUESTED or COMMENTED
	Reviewed time.Time
}

// PersonIssue is an issue a person opened.
type PersonIssue struct {
	Repo      string
	Number    int
	Title     string
	URL       string
	State     string // OPEN or CLOSED
	CreatedAt time.Time
	ClosedAt  time.Time
}

// PersonCommit is a commit a person wrote, on a default branch.
type PersonCommit struct {
	Repo    string
	SHA     string
	Message string // its first line
	URL     string
	At      time.Time
}

// Person is what someone did lately in the repositories you can see.
type Person struct {
	Login string
	Name  string
	// Opened are the pull requests they opened, Reviewed the ones of others
	// they reviewed, both updated since the start of the window.
	Opened   []PersonPR
	Reviewed []PersonPR
	Issues   []PersonIssue
	Commits  []PersonCommit
	// ForYou are their open pull requests that ask for your review; ForThem
	// your open pull requests that ask for theirs.
	ForYou  []PersonPR
	ForThem []PersonPR
	// Open are all the pull requests they have open, up to 100. Done are the
	// ones they opened that were merged or closed, ever, as far as read: the
	// most recently updated first, DoneNext the cursor of the page after them,
	// "" once all are read.
	Open     []PersonPR
	Done     []PersonPR
	DoneNext string
	// OpenCount, MergedCount and ClosedCount are how many of each GitHub holds.
	OpenCount, MergedCount, ClosedCount int
}

// validLogin is what a GitHub login looks like; a bot ends in [bot], and an
// Enterprise Managed User in _ and the short code of its enterprise.
var validLogin = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})(_[A-Za-z0-9]+)?(\[bot\])?$`)

// ValidLogin reports whether login can be a GitHub login.
func ValidLogin(login string) bool { return validLogin.MatchString(login) }

// searchName is how a search names login: a bot as app/name.
func searchName(login string) string {
	if name, ok := strings.CutSuffix(login, "[bot]"); ok {
		return "app/" + name
	}
	return login
}

const personPRFields = `fragment personPR on PullRequest {
  number title url state isDraft headRefName createdAt updatedAt mergedAt closedAt
  author { login }
  repository { nameWithOwner }
}`

const personQuery = `query Person($login: String!, $opened: String!, $reviewed: String!, $issues: String!, $forYou: String!, $forThem: String!,
    $open: String!, $done: String!, $merged: String!) {
  user(login: $login) { login name }
  opened: search(query: $opened, type: ISSUE, first: 50) { nodes { ...personPR } }
  reviewed: search(query: $reviewed, type: ISSUE, first: 30) { nodes { ...personPR
    ... on PullRequest { reviews(last: 1, author: $login) { nodes { state submittedAt } } } } }
  issues: search(query: $issues, type: ISSUE, first: 30) { nodes { ... on Issue {
    number title url state createdAt closedAt repository { nameWithOwner } } } }
  forYou: search(query: $forYou, type: ISSUE, first: 20) { nodes { ...personPR } }
  forThem: search(query: $forThem, type: ISSUE, first: 20) { nodes { ...personPR } }
  open: search(query: $open, type: ISSUE, first: 100) { issueCount nodes { ...personPR } }
  done: search(query: $done, type: ISSUE, first: 50) { issueCount pageInfo { hasNextPage endCursor } nodes { ...personPR } }
  merged: search(query: $merged, type: ISSUE, first: 1) { issueCount }
}
` + personPRFields

const personDoneQuery = `query PersonDone($q: String!, $after: String!) {
  search(query: $q, type: ISSUE, first: 50, after: $after) { pageInfo { hasNextPage endCursor } nodes { ...personPR } }
}
` + personPRFields

// personDoneSearch finds the pull requests who opened that were merged or closed.
func personDoneSearch(who string) string {
	return fmt.Sprintf("is:pr is:closed author:%s sort:updated-desc", who)
}

// donePage is a page of the merged or closed pull requests of a person.
type donePage struct {
	IssueCount int `json:"issueCount"`
	PageInfo   struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []personPRNode `json:"nodes"`
}

// next is the cursor of the page after p, "" for the last.
func (p donePage) next() string {
	if p.PageInfo.HasNextPage {
		return p.PageInfo.EndCursor
	}
	return ""
}

type personPRNode struct {
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	State       string    `json:"state"`
	IsDraft     bool      `json:"isDraft"`
	HeadRefName string    `json:"headRefName"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	MergedAt    time.Time `json:"mergedAt"`
	ClosedAt    time.Time `json:"closedAt"`
	Author      *struct {
		Login string `json:"login"`
	} `json:"author"`
	Repository struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Reviews struct {
		Nodes []struct {
			State       string    `json:"state"`
			SubmittedAt time.Time `json:"submittedAt"`
		} `json:"nodes"`
	} `json:"reviews"`
}

func (n personPRNode) pr() PersonPR {
	p := PersonPR{Repo: n.Repository.NameWithOwner, Number: n.Number, Title: n.Title, URL: n.URL, State: n.State, Draft: n.IsDraft,
		Branch: n.HeadRefName, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt, MergedAt: n.MergedAt, ClosedAt: n.ClosedAt}
	if n.Author != nil {
		p.Author = n.Author.Login
	}
	if r := n.Reviews.Nodes; len(r) > 0 {
		p.Review, p.Reviewed = r[len(r)-1].State, r[len(r)-1].SubmittedAt
	}
	return p
}

func prsOf(nodes []personPRNode) []PersonPR {
	var out []PersonPR
	for _, n := range nodes {
		if n.Number != 0 {
			out = append(out, n.pr())
		}
	}
	return out
}

// PersonActivity reads what login did since since: the pull requests they
// opened and reviewed, the issues they opened and the commits they wrote,
// in the repositories you can see. One GraphQL query and one commit search.
func (c *Client) PersonActivity(ctx context.Context, login string, since time.Time) (Person, error) {
	if !ValidLogin(login) {
		return Person{}, fmt.Errorf("%q is not a GitHub login", login)
	}
	who, day := searchName(login), since.UTC().Format("2006-01-02")
	vars := map[string]any{
		"login":    strings.TrimSuffix(login, "[bot]"),
		"opened":   fmt.Sprintf("is:pr author:%s updated:>=%s sort:updated-desc", who, day),
		"reviewed": fmt.Sprintf("is:pr reviewed-by:%s -author:%s updated:>=%s sort:updated-desc", who, who, day),
		"issues":   fmt.Sprintf("is:issue author:%s created:>=%s sort:created-desc", who, day),
		"forYou":   fmt.Sprintf("is:pr is:open author:%s review-requested:@me sort:updated-desc", who),
		"forThem":  fmt.Sprintf("is:pr is:open author:@me review-requested:%s sort:updated-desc", who),
		"open":     fmt.Sprintf("is:pr is:open author:%s archived:false sort:updated-desc", who),
		"done":     personDoneSearch(who),
		"merged":   fmt.Sprintf("is:pr is:merged author:%s", who),
	}
	var data struct {
		User *struct {
			Login string `json:"login"`
			Name  string `json:"name"`
		} `json:"user"`
		Opened   struct{ Nodes []personPRNode } `json:"opened"`
		Reviewed struct{ Nodes []personPRNode } `json:"reviewed"`
		Issues   struct {
			Nodes []struct {
				Number     int       `json:"number"`
				Title      string    `json:"title"`
				URL        string    `json:"url"`
				State      string    `json:"state"`
				CreatedAt  time.Time `json:"createdAt"`
				ClosedAt   time.Time `json:"closedAt"`
				Repository struct {
					NameWithOwner string `json:"nameWithOwner"`
				} `json:"repository"`
			} `json:"nodes"`
		} `json:"issues"`
		ForYou  struct{ Nodes []personPRNode } `json:"forYou"`
		ForThem struct{ Nodes []personPRNode } `json:"forThem"`
		Open    struct {
			IssueCount int            `json:"issueCount"`
			Nodes      []personPRNode `json:"nodes"`
		} `json:"open"`
		Done   donePage `json:"done"`
		Merged struct {
			IssueCount int `json:"issueCount"`
		} `json:"merged"`
	}
	// A bot is no user, so user is null for one; the searches still answer.
	if err := allowPartial(c.GraphQL(ctx, personQuery, vars, &data)); err != nil {
		return Person{}, err
	}
	p := Person{Login: login, Opened: prsOf(data.Opened.Nodes), Reviewed: prsOf(data.Reviewed.Nodes),
		ForYou: prsOf(data.ForYou.Nodes), ForThem: prsOf(data.ForThem.Nodes),
		Open: prsOf(data.Open.Nodes), Done: prsOf(data.Done.Nodes), DoneNext: data.Done.next(),
		OpenCount: data.Open.IssueCount, MergedCount: data.Merged.IssueCount, ClosedCount: max(data.Done.IssueCount-data.Merged.IssueCount, 0)}
	if data.User != nil && !strings.HasSuffix(login, "[bot]") { // a bot's name without [bot] may be someone else
		p.Name = data.User.Name
	}
	for _, n := range data.Issues.Nodes {
		if n.Number != 0 {
			p.Issues = append(p.Issues, PersonIssue{Repo: n.Repository.NameWithOwner, Number: n.Number, Title: n.Title, URL: n.URL,
				State: n.State, CreatedAt: n.CreatedAt, ClosedAt: n.ClosedAt})
		}
	}
	commits, err := c.personCommits(ctx, who, day)
	if err != nil {
		return p, err
	}
	p.Commits = commits
	return p, nil
}

// PersonDonePullRequests reads the next page of the merged or closed pull
// requests login opened, after the cursor a read before gave: one GraphQL
// request. next is the cursor of the page after it, "" once all are read.
func (c *Client) PersonDonePullRequests(ctx context.Context, login, after string) (prs []PersonPR, next string, err error) {
	if !ValidLogin(login) {
		return nil, "", fmt.Errorf("%q is not a GitHub login", login)
	}
	var data struct {
		Search donePage `json:"search"`
	}
	vars := map[string]any{"q": personDoneSearch(searchName(login)), "after": after}
	if err := allowPartial(c.GraphQL(ctx, personDoneQuery, vars, &data)); err != nil {
		return nil, "", err
	}
	return prsOf(data.Search.Nodes), data.Search.next(), nil
}

// personCommits searches the commits who wrote since day. GitHub searches
// only the default branches.
func (c *Client) personCommits(ctx context.Context, who, day string) ([]PersonCommit, error) {
	q := url.QueryEscape(fmt.Sprintf("author:%s author-date:>=%s", who, day))
	var res struct {
		Items []struct {
			SHA     string `json:"sha"`
			HTMLURL string `json:"html_url"`
			Commit  struct {
				Message string `json:"message"`
				Author  struct {
					Date time.Time `json:"date"`
				} `json:"author"`
			} `json:"commit"`
			Repository struct {
				FullName string `json:"full_name"`
			} `json:"repository"`
		} `json:"items"`
	}
	if err := c.Get(ctx, "search/commits?q="+q+"&sort=author-date&order=desc&per_page=50", &res); err != nil {
		return nil, err
	}
	var out []PersonCommit
	for _, it := range res.Items {
		msg, _, _ := strings.Cut(it.Commit.Message, "\n")
		out = append(out, PersonCommit{Repo: it.Repository.FullName, SHA: it.SHA, Message: msg, URL: it.HTMLURL, At: it.Commit.Author.Date})
	}
	return out, nil
}

// Member is someone in one of your organizations.
type Member struct {
	Login string `json:"l"`
	Name  string `json:"n,omitempty"`
	Org   string `json:"o"`
}

type memberPage struct {
	PageInfo struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []struct {
		Login string `json:"login"`
		Name  string `json:"name"`
	} `json:"nodes"`
}

const orgsQuery = `query {
  viewer { organizations(first: 100) { nodes { login
    membersWithRole(first: 100) { pageInfo { hasNextPage endCursor } nodes { login name } } } } }
}`

const membersQuery = `query($org: String!, $after: String) {
  organization(login: $org) { membersWithRole(first: 100, after: $after) { pageInfo { hasNextPage endCursor } nodes { login name } } }
}`

// OrgMembers reads the members of the organizations you belong to, each
// once, with the first organization they were found in: one GraphQL request
// for the organizations and their first 100 members, and one per further 100.
// Without the read:org scope GitHub lists only public memberships.
func (c *Client) OrgMembers(ctx context.Context) ([]Member, error) {
	var orgs struct {
		Viewer struct {
			Organizations struct {
				Nodes []struct {
					Login   string     `json:"login"`
					Members memberPage `json:"membersWithRole"`
				} `json:"nodes"`
			} `json:"organizations"`
		} `json:"viewer"`
	}
	// An organization your token isn't authorised for answers with an error; the others still count.
	if err := allowPartial(c.GraphQL(ctx, orgsQuery, nil, &orgs)); err != nil {
		return nil, err
	}
	var out []Member
	seen := map[string]bool{}
	for _, org := range orgs.Viewer.Organizations.Nodes {
		for page := org.Members; ; {
			for _, n := range page.Nodes {
				if n.Login != "" && !seen[strings.ToLower(n.Login)] {
					seen[strings.ToLower(n.Login)] = true
					out = append(out, Member{Login: n.Login, Name: n.Name, Org: org.Login})
				}
			}
			if !page.PageInfo.HasNextPage {
				break
			}
			var next struct {
				Organization struct {
					Members memberPage `json:"membersWithRole"`
				} `json:"organization"`
			}
			if err := c.GraphQL(ctx, membersQuery, map[string]any{"org": org.Login, "after": page.PageInfo.EndCursor}, &next); err != nil {
				return out, err
			}
			page = next.Organization.Members
		}
	}
	return out, nil
}
