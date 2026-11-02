package notes

import (
	"strings"
)

// Section represents an isolated structural block of a markdown note,
// delineated by markdown ATX headings (# through ######).
type Section struct {
	Ord         int      `json:"ord"`          // 0-indexed sequential order within the document
	HeadingPath []string `json:"heading_path"` // Hierarchical heading breadcrumb (e.g. ["Biology", "Cell", "Mitochondria"])
	StartLine   int      `json:"start_line"`   // 1-indexed starting line number in source markdown
	EndLine     int      `json:"end_line"`     // 1-indexed inclusive ending line number
	Hash        string   `json:"hash"`         // Semantic hash (SHA-256) of this section's normalized text
	Words       int      `json:"words"`        // Number of words in the section
	Content     string   `json:"content"`      // Raw markdown content of the section
}

// ParseSections parses a markdown document into heading-delimited sections in document order.
//
// Rules:
//  1. Headings inside fenced code blocks (```) are ignored so code comments are never
//     mistaken for document sections.
//  2. Heading stack is maintained hierarchically: encountering a level-2 heading (##) pops
//     any existing level-2 or deeper headings, preserving the ancestor path (e.g. [# H1, ## H2]).
//  3. Content prior to the first heading belongs to a root section with an empty HeadingPath.
//  4. Any section exceeding 1500 words is further partitioned by double-newline paragraphs
//     to prevent overflowing LLM prompt context windows during concept extraction.
func ParseSections(content string) []Section {
	lines := strings.Split(content, "\n")
	var sections []Section

	type headingFrame struct {
		level int
		text  string
	}

	var currentHeadings []headingFrame
	var sectionStart int
	var sectionLines []string

	flushSection := func(endLine int) {
		if len(sectionLines) == 0 {
			return
		}
		rawContent := strings.Join(sectionLines, "\n")
		headingPath := make([]string, len(currentHeadings))
		for i, h := range currentHeadings {
			headingPath[i] = h.text
		}
		sec := Section{
			Ord:         len(sections),
			HeadingPath: headingPath,
			StartLine:   sectionStart + 1,
			EndLine:     endLine,
			Hash:        SemanticHash(rawContent),
			Words:       WordCount(rawContent),
			Content:     rawContent,
		}

		// Split oversized sections (> 1500 words) by paragraph to keep extraction chunks manageable
		if sec.Words > 1500 {
			subSections := splitByParagraph(sec)
			sections = append(sections, subSections...)
		} else {
			sections = append(sections, sec)
		}

		sectionLines = nil
	}

	var inFencedCode bool
	for i, line := range lines {
		// Track fenced code blocks
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFencedCode = !inFencedCode
		}

		if !inFencedCode {
			level, heading := parseHeading(line)
			if level > 0 {
				flushSection(i) // end previous section at line i (exclusive)

				// Update heading stack: pop deeper or equal headings
				for len(currentHeadings) > 0 && currentHeadings[len(currentHeadings)-1].level >= level {
					currentHeadings = currentHeadings[:len(currentHeadings)-1]
				}
				currentHeadings = append(currentHeadings, headingFrame{level: level, text: heading})
				sectionStart = i
				continue
			}
		}

		sectionLines = append(sectionLines, line)
	}
	flushSection(len(lines))

	// Re-number sections sequentially
	for i := range sections {
		sections[i].Ord = i
	}

	return sections
}

// parseHeading returns the heading level (1-6) and text for an ATX markdown heading line.
// Returns (0, "") if the line is not an ATX heading.
func parseHeading(line string) (int, string) {
	level := 0
	for level < len(line) && line[level] == '#' {
		level++
	}
	if level == 0 || level > 6 {
		return 0, ""
	}
	if level >= len(line) || line[level] != ' ' {
		return 0, ""
	}
	return level, strings.TrimSpace(line[level+1:])
}

// splitByParagraph splits a large section into paragraph-sized sub-sections
// delineated by double newlines (\n\n).
func splitByParagraph(sec Section) []Section {
	paragraphs := strings.Split(sec.Content, "\n\n")
	var result []Section
	lineOffset := sec.StartLine - 1

	for _, para := range paragraphs {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		paraLines := strings.Split(para, "\n")
		result = append(result, Section{
			HeadingPath: sec.HeadingPath,
			StartLine:   lineOffset + 1,
			EndLine:     lineOffset + len(paraLines),
			Hash:        SemanticHash(para),
			Words:       WordCount(para),
			Content:     para,
		})
		lineOffset += len(paraLines) + 1 // +1 for blank separator line
	}
	return result
}
