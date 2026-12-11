package gui

import (
	"cmp"
	"slices"
	"time"
)

// emojiUse is how often and when an emoji was last picked, with what draws
// it, as the picker's cells do.
type emojiUse struct {
	Count int       `json:"n"`
	Last  time.Time `json:"at"`
	Text  string    `json:"text"`
	Name  string    `json:"name"`
	URL   string    `json:"url,omitempty"`
}

// maxFrequent is how many emoji Frequently Used shows, two rows of Discord's.
const maxFrequent = 18

// noteEmojiUse counts the emoji of cl as picked.
func (c *chatView) noteEmojiUse(cl *emojiCell) {
	app := &c.u.app
	if app.EmojiUse == nil {
		app.EmojiUse = make(map[string]emojiUse)
	}
	key := cl.text
	u := app.EmojiUse[key]
	u.Count++
	u.Last = time.Now()
	u.Text, u.Name, u.URL = cl.text, cl.name, cl.url
	app.EmojiUse[key] = u
	// Kept to the most used: the list would otherwise only grow.
	if len(app.EmojiUse) > 200 {
		least, lk := 1<<30, ""
		for k, v := range app.EmojiUse {
			if v.Count < least {
				least, lk = v.Count, k
			}
		}
		delete(app.EmojiUse, lk)
	}
	c.u.saveAppSettings()
}

// frequentEmoji are the cells of the emoji picked most, the most first, the
// newest of those picked as often first.
func (c *chatView) frequentEmoji(p *emojiPicker) []*emojiCell {
	uses := make([]emojiUse, 0, len(c.u.app.EmojiUse))
	for _, u := range c.u.app.EmojiUse {
		uses = append(uses, u)
	}
	sortEmojiUses(uses)
	var cells []*emojiCell
	for _, u := range uses[:min(len(uses), maxFrequent)] {
		// The same cell as in its own section, keyed apart so both draw.
		cl := p.cell("freq:"+u.Text, u.Text, u.Name, u.URL)
		cells = append(cells, cl)
	}
	return cells
}

// sortEmojiUses puts the emoji picked most first, the newest of those
// picked as often first.
func sortEmojiUses(uses []emojiUse) {
	slices.SortFunc(uses, func(a, b emojiUse) int {
		if a.Count != b.Count {
			return cmp.Compare(b.Count, a.Count)
		}
		return b.Last.Compare(a.Last)
	})
}
