// Package workshop lists the items of a Steam Workshop collection (public
// Steam Web API calls that need no key) so the launcher can tell which
// Metrostroi addons are missing for single player.
package workshop

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Item struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

var client = &http.Client{Timeout: 20 * time.Second}

func post(ctx context.Context, endpoint string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("Steam API: HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

type child struct {
	ID       string `json:"publishedfileid"`
	FileType int    `json:"filetype"` // 2 = collection
}

// Collection returns the items of a collection with their titles, following
// nested collections one level deep.
func Collection(ctx context.Context, id string) ([]Item, error) {
	kids, err := children(ctx, id)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, c := range kids {
		if c.FileType == 2 {
			sub, err := children(ctx, c.ID)
			if err != nil {
				continue
			}
			for _, s := range sub {
				if s.FileType != 2 {
					ids = append(ids, s.ID)
				}
			}
			continue
		}
		ids = append(ids, c.ID)
	}
	return titles(ctx, ids)
}

func children(ctx context.Context, id string) ([]child, error) {
	var r struct {
		Response struct {
			Details []struct {
				Children []child `json:"children"`
			} `json:"collectiondetails"`
		} `json:"response"`
	}
	f := url.Values{"collectioncount": {"1"}, "publishedfileids[0]": {id}}
	if err := post(ctx, "https://api.steampowered.com/ISteamRemoteStorage/GetCollectionDetails/v1/", f, &r); err != nil {
		return nil, err
	}
	var out []child
	for _, d := range r.Response.Details {
		out = append(out, d.Children...)
	}
	return out, nil
}

func titles(ctx context.Context, ids []string) ([]Item, error) {
	out := make([]Item, 0, len(ids))
	for start := 0; start < len(ids); start += 100 {
		end := min(start+100, len(ids))
		f := url.Values{"itemcount": {strconv.Itoa(end - start)}}
		for i, id := range ids[start:end] {
			f.Set(fmt.Sprintf("publishedfileids[%d]", i), id)
		}
		var r struct {
			Response struct {
				Details []struct {
					ID    string `json:"publishedfileid"`
					Title string `json:"title"`
				} `json:"publishedfiledetails"`
			} `json:"response"`
		}
		if err := post(ctx, "https://api.steampowered.com/ISteamRemoteStorage/GetPublishedFileDetails/v1/", f, &r); err != nil {
			return nil, err
		}
		got := map[string]string{}
		for _, d := range r.Response.Details {
			got[d.ID] = d.Title
		}
		for _, id := range ids[start:end] {
			t := got[id]
			if t == "" {
				t = id
			}
			out = append(out, Item{id, t})
		}
	}
	return out, nil
}
