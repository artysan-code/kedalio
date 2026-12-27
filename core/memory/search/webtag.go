package search

import "strings"

// WebTag stands in a text before words a chat on the web wrote (tasks.WebMark). It is no word of the text: the word
// index keeps a stand-in with no letters in it, or a search for «web» would find every such line.
const WebTag = "⟨web⟩"

const webStandIn = "⟨∙⟩"

func hideTag(s string) string { return strings.ReplaceAll(s, WebTag, webStandIn) }

func showTag(s string) string { return strings.ReplaceAll(s, webStandIn, WebTag) }
