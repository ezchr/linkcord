package gui

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync/atomic"

	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/utils/httputil"
)

// cloudUpload puts the file at path in Discord's storage, as its client
// sends attachments: Discord gives an upload URL for it, the file goes
// there whole, with no time limit, and the message then names it. sent
// counts the bytes as they go, for the progress shown.
func (c *chatView) cloudUpload(chID discord.ChannelID, path, name string, size int64, sent *atomic.Int64) (api.UploadedAttachment, error) {
	type slot struct {
		UploadURL      string `json:"upload_url"`
		UploadFilename string `json:"upload_filename"`
	}
	body := map[string]any{"files": []map[string]any{{"filename": name, "file_size": size, "id": "0", "is_clip": false}}}
	res, err := c.st.Client.RequestJSON[struct {
		Attachments []slot `json:"attachments"`
	}]("POST", api.EndpointChannels+chID.String()+"/attachments", httputil.WithJSONBody(body))
	if err != nil {
		return api.UploadedAttachment{}, fmt.Errorf("could not get a place to upload %q: %w", name, err)
	}
	if len(res.Attachments) == 0 || res.Attachments[0].UploadURL == "" {
		return api.UploadedAttachment{}, fmt.Errorf("Discord gave no place to upload %q", name)
	}
	s := res.Attachments[0]
	f, err := os.Open(path)
	if err != nil {
		return api.UploadedAttachment{}, err
	}
	defer f.Close()
	req, err := http.NewRequestWithContext(context.Background(), "PUT", s.UploadURL, &countingReader{r: f, n: sent})
	if err != nil {
		return api.UploadedAttachment{}, err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return api.UploadedAttachment{}, fmt.Errorf("could not upload %q: %w", name, err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return api.UploadedAttachment{}, fmt.Errorf("could not upload %q: %s", name, resp.Status)
	}
	return api.UploadedAttachment{Filename: name, UploadedFilename: s.UploadFilename}, nil
}
