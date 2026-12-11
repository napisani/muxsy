package theme

import (
	"charm.land/glamour/v2/ansi"
	glamourstyles "charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"
)

func (t Theme) markdownStyle() ansi.StyleConfig {
	style := glamourstyles.DarkStyleConfig
	zero := uint(0)
	style.Document = ansi.StyleBlock{StylePrimitive: ansi.StylePrimitive{Color: &t.Text}, Margin: &zero}
	style.Heading.Color = &t.Key
	// The preview is too narrow to spend columns on Markdown heading markers.
	for _, heading := range []*ansi.StyleBlock{&style.H1, &style.H2, &style.H3, &style.H4, &style.H5, &style.H6} {
		*heading = ansi.StyleBlock{StylePrimitive: ansi.StylePrimitive{Bold: style.Heading.Bold}}
	}
	style.BlockQuote.Color = &t.Heading
	style.HorizontalRule.Color = &t.Heading
	style.Link.Color = &t.Key
	style.LinkText.Color = &t.Key
	style.Image.Color = &t.Key
	style.ImageText.Color = &t.Heading
	style.Code.Color = &t.Filter
	style.Code.BackgroundColor = nil
	style.CodeBlock.Color = &t.Text
	style.CodeBlock.Margin = &zero
	style.CodeBlock.Chroma = nil
	style.CodeBlock.Theme = catppuccinMochaName
	if t.Name == kanagawaDragonName {
		applyDragonMarkdown(&style)
	}
	return style
}

func applyDragonMarkdown(style *ansi.StyleConfig) {
	gold, aqua, muted, red := dragonGold, dragonAqua, dragonMuted, dragonRed
	style.Heading.Color = &gold
	style.HorizontalRule.Format = "\n────────\n"
	style.LinkText.Color = &aqua
	style.Link.Color = &muted
	style.Image.Color = &muted
	style.ImageText.Color = &aqua
	style.Code.StylePrimitive = ansi.StylePrimitive{Color: &aqua}
	style.Item = ansi.StylePrimitive{Color: &red, Prefix: style.Item.BlockPrefix}
	style.Enumeration = ansi.StylePrimitive{Color: &red, Prefix: style.Enumeration.BlockPrefix}
	border := lipgloss.NewStyle().Foreground(lipgloss.Color(dragonBlue)).Render("│ ")
	style.BlockQuote.IndentToken = &border

	// Glamour registers only one custom Chroma style per process. Mocha uses
	// Chroma's named preset so it never competes for that slot.
	style.CodeBlock.Chroma = dragonSyntax()
	style.CodeBlock.Theme = ""
}

func dragonSyntax() *ansi.Chroma {
	ink := func(color string) ansi.StylePrimitive { return ansi.StylePrimitive{Color: &color} }
	body, keyword, typeName := ink(dragonText), ink(dragonPurple), ink(dragonAqua)
	comment, str, number := ink(dragonMuted), ink(dragonGreen), ink(dragonOrange)
	return &ansi.Chroma{
		Text: body, Error: ink(dragonRed), Comment: comment, CommentPreproc: comment,
		Keyword: keyword, KeywordReserved: keyword, KeywordNamespace: keyword, KeywordType: typeName,
		Operator: keyword, Punctuation: body, Name: body, NameBuiltin: typeName,
		NameTag: keyword, NameAttribute: body, NameClass: typeName, NameConstant: number,
		NameDecorator: keyword, NameException: typeName, NameFunction: ink(dragonBlue), NameOther: body,
		Literal: number, LiteralNumber: number, LiteralDate: number, LiteralString: str, LiteralStringEscape: str,
		GenericDeleted: ink(dragonRed), GenericInserted: str, GenericSubheading: ink(dragonGold),
	}
}
