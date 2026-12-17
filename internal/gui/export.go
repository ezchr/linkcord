package gui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ayn2op/arikawa/v3/discord"
)

// exportedMessage is one message as Export Chat writes it to JSON.
type exportedMessage struct {
	ID          string               `json:"id"`
	Time        time.Time            `json:"time"`
	Edited      *time.Time           `json:"edited,omitempty"`
	AuthorID    string               `json:"author_id"`
	Author      string               `json:"author"`
	Username    string               `json:"username"`
	Content     string               `json:"content"`
	ReplyTo     string               `json:"reply_to,omitempty"`
	Attachments []discord.Attachment `json:"attachments,omitempty"`
	Embeds      []discord.Embed      `json:"embeds,omitempty"`
	Stickers    []string             `json:"stickers,omitempty"`
}

// exportChat saves what Linkcord already holds of a channel or thread, the
// messages shown and those in the local cache, to Markdown and JSON in the
// Downloads folder. It asks Discord for nothing: older messages are in it
// only when they were scrolled to first.
func (c *chatView) exportChat(ch discord.Channel) {
	byID := make(map[discord.MessageID]discord.Message)
	if msgs, err := c.st.Cabinet.Messages(ch.ID); err == nil {
		for _, m := range msgs {
			byID[m.ID] = m
		}
	}
	for _, m := range c.exportBuf[ch.ID] {
		byID[m.ID] = m
	}
	if c.selChannel != nil && c.selChannel.ID == ch.ID {
		for _, m := range c.messages {
			byID[m.ID] = m
		}
	}
	msgs := make([]discord.Message, 0, len(byID))
	for _, m := range byID {
		msgs = append(msgs, m)
	}
	slices.SortFunc(msgs, func(a, b discord.Message) int { return cmp.Compare(a.ID, b.ID) })
	if len(msgs) == 0 {
		c.showNotice("Nothing loaded to export")
		return
	}

	name := cmp.Or(ch.Name, c.dmName(ch), ch.ID.String())
	out := make([]exportedMessage, 0, len(msgs))
	var md strings.Builder
	fmt.Fprintf(&md, "# %s\n\nChannel %s · %d messages · exported %s\n\n", name, ch.ID, len(msgs), time.Now().Format(time.RFC3339))
	for _, m := range msgs {
		author := c.authorName(ch.GuildID, m)
		e := exportedMessage{
			ID: m.ID.String(), Time: m.ID.Time(), AuthorID: m.Author.ID.String(),
			Author: author, Username: m.Author.Username, Content: m.Content,
			Attachments: m.Attachments, Embeds: m.Embeds,
		}
		if m.EditedTimestamp.IsValid() {
			t := m.EditedTimestamp.Time()
			e.Edited = &t
		}
		if m.Reference != nil && m.Reference.MessageID.IsValid() {
			e.ReplyTo = m.Reference.MessageID.String()
		}
		for _, s := range m.Stickers {
			e.Stickers = append(e.Stickers, s.Name)
		}
		out = append(out, e)

		fmt.Fprintf(&md, "### %s (@%s) · %s", author, m.Author.Username, e.Time.Local().Format("2006-01-02 15:04:05"))
		if e.Edited != nil {
			md.WriteString(" (edited)")
		}
		md.WriteString("\n")
		if e.ReplyTo != "" {
			fmt.Fprintf(&md, "> reply to message %s\n", e.ReplyTo)
		}
		if m.Content != "" {
			md.WriteString("\n" + m.Content + "\n")
		}
		for _, a := range m.Attachments {
			fmt.Fprintf(&md, "\n- Attachment: [%s](%s)\n", a.Filename, a.URL)
		}
		for _, s := range e.Stickers {
			fmt.Fprintf(&md, "\n- Sticker: %s\n", s)
		}
		for _, em := range m.Embeds {
			md.WriteString("\n> **Embed**")
			if em.Title != "" {
				md.WriteString(": " + em.Title)
			}
			md.WriteString("\n")
			if em.URL != "" {
				md.WriteString("> " + em.URL + "\n")
			}
			if em.Description != "" {
				md.WriteString("> " + strings.ReplaceAll(em.Description, "\n", "\n> ") + "\n")
			}
			for _, f := range em.Fields {
				fmt.Fprintf(&md, "> **%s**: %s\n", f.Name, strings.ReplaceAll(f.Value, "\n", " "))
			}
			if em.Image != nil && em.Image.URL != "" {
				md.WriteString("> image: " + em.Image.URL + "\n")
			}
			if em.Video != nil && em.Video.URL != "" {
				md.WriteString("> video: " + em.Video.URL + "\n")
			}
		}
		md.WriteString("\n")
	}

	dir := downloadsDir()
	base := filepath.Join(dir, safeFileName(fmt.Sprintf("%s-%s-%s", name, ch.ID, time.Now().Format("20060102-150405"))))
	js, err := json.MarshalIndent(map[string]any{
		"channel_id": ch.ID.String(), "guild_id": ch.GuildID.String(), "name": name,
		"exported": time.Now(), "messages": out,
	}, "", "  ")
	if err == nil {
		err = os.MkdirAll(dir, 0o755)
	}
	if err == nil {
		err = os.WriteFile(base+".json", js, 0o644)
	}
	if err == nil {
		err = os.WriteFile(base+".md", []byte(md.String()), 0o644)
	}
	if err != nil {
		c.showNotice("Export failed: " + err.Error())
		return
	}
	c.showNotice(fmt.Sprintf("Saved %d messages to Downloads", len(msgs)))
}

// keepForExport adds the open channel's messages to exportBuf, so that those
// the list lets go of are still exported.
func (c *chatView) keepForExport() {
	if c.selChannel == nil {
		return
	}
	if c.exportBuf == nil {
		c.exportBuf = make(map[discord.ChannelID]map[discord.MessageID]discord.Message)
	}
	buf := c.exportBuf[c.selChannel.ID]
	if buf == nil {
		buf = make(map[discord.MessageID]discord.Message)
		c.exportBuf[c.selChannel.ID] = buf
	}
	for _, m := range c.messages {
		buf[m.ID] = m
	}
}
