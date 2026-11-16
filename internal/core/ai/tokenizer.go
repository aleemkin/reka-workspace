package ai

import (
	"fmt"

	"github.com/dlclark/regexp2"
)

// The vocabulary and pre-tokenization pattern are o200k_base from tiktoken-go
// v0.7.0 (MIT). The exported decoder supplies the exact rank table; no vocabulary
// is downloaded at runtime. A typed heap preserves the upstream leftmost-rank
// merge order without its quadratic scan on a multi-megabyte code/word fragment.
const o200kPattern = `[^\r\n\p{L}\p{N}]?[\p{Lu}\p{Lt}\p{Lm}\p{Lo}\p{M}]*[\p{Ll}\p{Lm}\p{Lo}\p{M}]+(?i:'s|'t|'re|'ve|'m|'ll|'d)?|[^\r\n\p{L}\p{N}]?[\p{Lu}\p{Lt}\p{Lm}\p{Lo}\p{M}]+[\p{Ll}\p{Lm}\p{Lo}\p{M}]*(?i:'s|'t|'re|'ve|'m|'ll|'d)?|\p{N}{1,3}| ?[^\s\p{L}\p{N}]+[\r\n/]*|\s*[\r\n]+|\s+(?!\S)|\s+`

var tokenRanks map[string]uint32
var tokenPattern *regexp2.Regexp

// Called under tokenMu. Short inputs keep the upstream implementation; this
// changes the counting algorithm only, never admission limits or source text.
func fastCount(input string) (int, error) {
	if tokenRanks == nil {
		tokenRanks = make(map[string]uint32, 200000)
		for id := uint(0); id < 200000; id++ {
			piece, err := tokenCodec.Decode([]uint{id})
			if err == nil {
				tokenRanks[piece] = uint32(id)
			}
		}
		tokenPattern = regexp2.MustCompile(o200kPattern, regexp2.None)
	}
	count := 0
	match, err := tokenPattern.FindStringMatch(input)
	for match != nil && err == nil {
		piece := match.String()
		if _, present := tokenRanks[piece]; present {
			count++
		} else {
			count += mergeCount(piece)
		}
		match, err = tokenPattern.FindNextMatch(match)
	}
	if err != nil {
		return 0, fmt.Errorf("tokenizer matching: %w", err)
	}
	return count, nil
}

type mergeNode struct {
	next, previous int32
	version        uint32
}
type mergeEdge struct {
	rank    uint32
	index   int32
	version uint32
}
type edgeHeap []mergeEdge

func edgeLess(a, b mergeEdge) bool { return a.rank < b.rank || (a.rank == b.rank && a.index < b.index) }
func (h *edgeHeap) push(edge mergeEdge) {
	*h = append(*h, edge)
	i := len(*h) - 1
	for i > 0 {
		parent := (i - 1) / 2
		if !edgeLess((*h)[i], (*h)[parent]) {
			break
		}
		(*h)[i], (*h)[parent] = (*h)[parent], (*h)[i]
		i = parent
	}
}
func (h *edgeHeap) pop() mergeEdge {
	first := (*h)[0]
	last := len(*h) - 1
	(*h)[0] = (*h)[last]
	*h = (*h)[:last]
	for i := 0; ; {
		left := i*2 + 1
		if left >= len(*h) {
			break
		}
		best := left
		if right := left + 1; right < len(*h) && edgeLess((*h)[right], (*h)[left]) {
			best = right
		}
		if !edgeLess((*h)[best], (*h)[i]) {
			break
		}
		(*h)[i], (*h)[best] = (*h)[best], (*h)[i]
		i = best
	}
	return first
}
func mergeCount(piece string) int {
	if len(piece) == 0 {
		return 0
	}
	nodes := make([]mergeNode, len(piece))
	edges := make(edgeHeap, 0, len(piece))
	for i := range nodes {
		nodes[i] = mergeNode{next: int32(i + 1), previous: int32(i - 1)}
	}
	nodes[len(nodes)-1].next = -1
	add := func(index int32) {
		if index < 0 {
			return
		}
		node := nodes[index]
		if node.next < 0 {
			return
		}
		end := nodes[node.next].next
		if end < 0 {
			end = int32(len(piece))
		}
		if rank, present := tokenRanks[piece[index:end]]; present {
			edges.push(mergeEdge{rank, index, node.version})
		}
	}
	for i := 0; i < len(nodes)-1; i++ {
		add(int32(i))
	}
	count := len(nodes)
	for len(edges) > 0 {
		edge := edges.pop()
		index := edge.index
		if nodes[index].next < 0 || nodes[index].version != edge.version {
			continue
		}
		right := nodes[index].next
		after := nodes[right].next
		nodes[index].next = after
		nodes[index].version++
		nodes[right].next = -2 // removed node; no pending edge from it remains valid
		if after >= 0 {
			nodes[after].previous = index
		}
		count--
		add(index)
		previous := nodes[index].previous
		if previous >= 0 {
			nodes[previous].version++
			add(previous)
		}
	}
	return count
}
