package search

import "strings"

// WebTag stood, up to 1.15.0, in a text before words a chat on the web wrote (tasks.Marked). It is no word of the text: the word
// index keeps a stand-in with no letters in it, or a search for «web» would find every such line.
const WebTag = "⟨web⟩"

const webStandIn = "⟨∙⟩"

func hideTag(s string) string { return strings.ReplaceAll(s, WebTag, webStandIn) }

func showTag(s string) string { return strings.ReplaceAll(s, webStandIn, WebTag) }
