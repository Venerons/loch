package main

import (
	"fmt"
	"html"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// A lesson is a file such as tour/1-basics/02-variables.loch. It begins with a comment
// that contains the text, whose first line is the title, and the rest is the program:
// this way a lesson is a Loch program too, which the tests can execute. An exercise
// also has a solution, in the file 02-variables.solution.loch.
type lesson struct {
	ID       string `json:"id"`
	Chapter  string `json:"chapter"`
	Title    string `json:"title"`
	Text     string `json:"text"` // HTML
	Code     string `json:"code"`
	Solution string `json:"solution,omitempty"`
	Strict   bool   `json:"strict,omitempty"`
}

// chapters contains the titles of the chapters, by directory.
var chapters = map[string]string{
	"1-basics":             "First steps",
	"2-functions-and-data": "Functions and data",
	"3-types":              "Types",
	"4-modelling-data":     "Modelling data",
	"5-errors":             "Errors",
	"6-concurrency":        "Concurrency",
	"7-going-further":      "Going further",
}

// strictLessons contains the lessons whose program the page checks in strict mode.
var strictLessons = map[string]bool{"strict": true, "add-types": true}

const solutionEnd = ".solution.loch"

// readLessons returns the lessons in the order of their files.
func readLessons() ([]lesson, error) {
	paths, err := fs.Glob(files, "tour/*/*.loch")
	if err != nil {
		return nil, err
	}
	var list []lesson
	for _, name := range paths {
		if strings.HasSuffix(name, solutionEnd) {
			continue
		}
		content, err := files.ReadFile(name)
		if err != nil {
			return nil, err
		}
		text, code, found := strings.Cut(strings.TrimPrefix(string(content), "/*\n# "), "\n*/\n")
		title, text, _ := strings.Cut(text, "\n")
		chapter := chapters[path.Base(path.Dir(name))]
		if !found || chapter == "" {
			return nil, fmt.Errorf("%s does not begin with the text of the lesson, or is not in a known chapter", name)
		}
		_, id, _ := strings.Cut(strings.TrimSuffix(path.Base(name), ".loch"), "-")
		// Only the exercises have a solution.
		solution, _ := files.ReadFile(strings.TrimSuffix(name, ".loch") + solutionEnd)
		list = append(list, lesson{id, chapter, title, toHTML(text), code, string(solution), strictLessons[id]})
	}
	return list, nil
}

var (
	bold = regexp.MustCompile(`\*\*(.+?)\*\*`)
	link = regexp.MustCompile(`\[(.+?)\]\((.+?)\)`)
)

// toHTML converts the few parts of Markdown that the lessons use: paragraphs, lists,
// `code`, **bold** and [links](address).
func toHTML(text string) string {
	var out strings.Builder
	for block := range strings.SplitSeq(strings.TrimSpace(text), "\n\n") {
		if items, isList := strings.CutPrefix(block, "- "); isList {
			out.WriteString("<ul>")
			for item := range strings.SplitSeq(items, "\n- ") {
				out.WriteString("<li>" + inline(item) + "</li>")
			}
			out.WriteString("</ul>")
		} else {
			out.WriteString("<p>" + inline(block) + "</p>")
		}
	}
	return out.String()
}

func inline(text string) string {
	// The parts in odd positions are between backquotes: nothing in them is special.
	parts := strings.Split(html.EscapeString(text), "`")
	for i, part := range parts {
		if i%2 == 1 {
			parts[i] = "<code>" + part + "</code>"
		} else {
			parts[i] = link.ReplaceAllString(bold.ReplaceAllString(part, "<strong>$1</strong>"), `<a href="$2">$1</a>`)
		}
	}
	return strings.Join(parts, "")
}
