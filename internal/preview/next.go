package preview

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	cs "github.com/iilei/canned-schedules"

	"github.com/iilei/canned-schedules-companion/internal/playground"
	"github.com/iilei/canned-schedules-companion/internal/seal"
)

// CanonicalMarker starts the comment's second line for a valid schedule: the digest of its canonical form,
// "<!-- canned-schedules:canonical sha256:<hex> -->". The review finds the issue a merge request's schedule comes
// from by it: the playground and the direct links carry the canonical form, which is the same text for the same
// schedule whatever prose the issue holds.
const CanonicalMarker = "<!-- canned-schedules:canonical "

// MaxDirectLink caps a direct link in bytes. GitLab answers longer addresses with 414 from about 8 KB on; a
// longer schedule is copied from the comment instead.
const MaxDirectLink = 8000

const sha256Prefix = "sha256:"

// canonicalLines is how many lines ParseCanonical splits off: the marker line, the canonical line and the rest.
const canonicalLines = 3

// catalogDir is the rule site.json uses for catalog.dir: relative segments, none starting with a dot.
var catalogDir = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*(?:/[A-Za-z0-9_][A-Za-z0-9._-]*)*$`)

var errCatalogDir = errors.New("want a relative folder such as schedules")

// Next is where a valid schedule's author opens their own merge request when the catalog has no playground: the
// forge's pages for the catalog's target branch. Exists is whether the schedule's file is already in the catalog
// (a change rather than a new file); the caller reads it from a checkout of the branch.
type Next struct {
	// Exists reports whether the catalog has the file already.
	Exists func(file string) bool
	// Targets are the forge's pages (playground.ProposeTargets).
	Targets *playground.Targets
	// Forge is playground.GitHub or playground.GitLab: it names the request.
	Forge string
	// CatalogDir is the catalog's folder in the repository.
	CatalogDir string
}

// NewNext checks the catalog folder and builds the forge's pages for o.
func NewNext(o *playground.Options, exists func(file string) bool) (*Next, error) {
	if o.CatalogDir == "" {
		o.CatalogDir = "schedules"
	}

	if !catalogDir.MatchString(o.CatalogDir) {
		return nil, fmt.Errorf("--catalog-dir %q: %w", o.CatalogDir, errCatalogDir)
	}

	t, err := playground.ProposeTargets(o)
	if err != nil {
		return nil, err
	}

	return &Next{Exists: exists, Targets: t, Forge: o.Forge, CatalogDir: o.CatalogDir}, nil
}

// CanonicalDigest is the digest of a schedule's canonical form, written as Docker writes digests.
func CanonicalDigest(canonical []byte) string {
	sum := sha256.Sum256(canonical)

	return sha256Prefix + hex.EncodeToString(sum[:])
}

// CanonicalLine is the comment's hidden line with the canonical form's digest.
func CanonicalLine(digest string) string { return CanonicalMarker + digest + " " + markerEnd }

// ParseCanonical reads the canonical form's digest from a preview comment's second line, or reports false.
func ParseCanonical(comment string) (string, bool) {
	lines := strings.SplitN(comment, "\n", canonicalLines)
	if len(lines) < canonicalLines-1 {
		return "", false
	}

	rest, ok := strings.CutPrefix(strings.TrimRight(lines[1], "\r"), CanonicalMarker)
	if !ok {
		return "", false
	}

	digest, ok := strings.CutSuffix(rest, " "+markerEnd)
	hexPart, prefixed := strings.CutPrefix(digest, sha256Prefix)

	if !ok || !prefixed || len(hexPart) != sha256.Size*2 || !isHex(hexPart) {
		return "", false
	}

	return digest, true
}

func isHex(s string) bool {
	_, err := hex.DecodeString(s)

	return err == nil && strings.ToLower(s) == s
}

// section is the comment's next step for a valid schedule named file (cs.FileName of its H1) with its canonical
// text: a link to the forge's new-file page, prefilled, for a new schedule; the edit page and the text to copy for
// one the catalog has, since neither forge prefills an edit page; the empty new-file page and the text to copy when
// the link would be too long.
func (n *Next) section(file string, canonical []byte) string {
	p := path.Join(n.CatalogDir, file)
	request := "merge request"

	if n.Forge == playground.GitHub {
		request = "pull request"
	}

	var b strings.Builder

	b.WriteString("\n**Next step:** ")

	switch link := playground.Fill(n.Targets.Create, p, string(canonical)); {
	case n.Exists(file):
		fmt.Fprintf(&b, "`%s` is in the catalog already. Copy the schedule below, [open the file for editing](%s), "+
			"replace its content with it and propose the change as a %s from your own account.\n",
			p, parens.Replace(playground.Fill(n.Targets.Edit, p, "")), request)
	case len(link) > MaxDirectLink:
		fmt.Fprintf(&b, "this schedule is too long for a prefilled link. Copy it below, [create `%s`](%s), paste "+
			"it and propose it as a %s from your own account.\n",
			p, parens.Replace(playground.Fill(n.Targets.Create, p, "")), request)
	default:
		fmt.Fprintf(&b, "[Create a %s](%s) that adds `%s` with this schedule, from your own account.\n",
			request, parens.Replace(link), p)

		return b.String()
	}

	f := Fence(string(canonical))
	b.WriteString("\n<details><summary>Schedule to copy</summary>\n\n" + f + "markdown\n")
	b.Write(canonical)
	b.WriteString(f + "\n\n</details>\n")

	return b.String()
}

// key is what of n changes r's comment, for the stamp: the pages, the folder and whether the file exists. Nil for
// no direct links or an invalid schedule, so those stamps don't change.
func (n *Next) key(r *cs.Result) []string {
	if n == nil || !r.Valid() {
		return nil
	}

	file := cs.FileName(r.Output.Name)

	return []string{n.Targets.Create, n.Targets.Edit, n.CatalogDir, strconv.FormatBool(n.Exists(file))}
}

// readyHint is what a valid schedule's comment says in place of the next step while the issue's Ready box isn't
// ticked, or "" once it is.
func readyHint(body string) string {
	box, ticked := seal.Ready(body)

	switch {
	case ticked:
		return ""
	case box:
		return "\n**Next step:** when the schedule is done, tick **Ready** at the end of the issue. That seals the " +
			"schedule, names everyone who worked on it, and shows how to propose it.\n"
	default:
		return "\n**Next step:** when the schedule is done, add the line `- [x] Ready` at the end of the issue. That " +
			"seals the schedule, names everyone who worked on it, and shows how to propose it.\n"
	}
}
