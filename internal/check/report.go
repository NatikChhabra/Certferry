package check

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// WriteJSON prints results as one JSON document.
func WriteJSON(w io.Writer, rs []Result) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		Results []Result `json:"results"`
	}{rs})
}

// WriteText prints a plain report, one block per target, then a summary.
func WriteText(w io.Writer, rs []Result) {
	var nBreak, nAction, nErr, nOK int
	for _, r := range rs {
		fmt.Fprintf(w, "%s\n", r.Target)
		if r.Error != "" {
			nErr++
			fmt.Fprintf(w, "  ERROR   %s\n\n", r.Error)
			continue
		}
		trust := "trusted"
		if !r.Trusted {
			trust = "NOT trusted: " + r.TrustError
		}
		fmt.Fprintf(w, "  cert    %s, %s, %d-day cert, %d days left (%s)\n",
			r.Subject, r.KeyType, *r.Lifetime, *r.DaysLeft, r.NotAfter.UTC().Format("2006-01-02"))
		var links []string
		for i, l := range r.Chain {
			s := l.Name + " [" + l.KeyType + "]"
			if l.From != "served" {
				if i > 0 && r.Chain[i-1].Name == l.Name {
					// Server sent a cross-signed copy of the root; show the
					// store's self-signed one as a note, not a new hop.
					links[len(links)-1] += " (self-signed copy in trust store)"
					continue
				}
				s += " (" + l.From + ")"
			}
			links = append(links, s)
		}
		fmt.Fprintf(w, "  chain   %s\n", strings.Join(links, " -> "))
		fmt.Fprintf(w, "  trust   %s\n", trust)
		if len(r.Findings) == 0 {
			fmt.Fprintf(w, "  OK      nothing breaks at the 2027 or 2029 changes\n")
		}
		for _, f := range r.Findings {
			fmt.Fprintf(w, "  %-7s %s\n", f.Severity, f.Message)
		}
		switch r.Worst() {
		case Breaks:
			nBreak++
		case Action:
			nAction++
		default:
			nOK++
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "%d checked: %d break, %d need action, %d fine, %d could not be checked\n",
		len(rs), nBreak, nAction, nOK, nErr)
}

// ExitCode is 2 if anything breaks, 1 if anything needs action or failed, else 0.
func ExitCode(rs []Result) int {
	code := 0
	for _, r := range rs {
		if r.Error != "" && code < 1 {
			code = 1
		}
		switch r.Worst() {
		case Breaks:
			return 2
		case Action:
			code = 1
		}
	}
	return code
}
