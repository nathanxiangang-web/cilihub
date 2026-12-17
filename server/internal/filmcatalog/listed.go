package filmcatalog

import (
	"context"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// Keep OpenList file signatures in memory only. The relative path returned by
// the catalog belongs to the OpenList account, while /d uses its full path.
type listedDownload struct {
	address string
	expires int64
}

func (o *openList) indexDownloads(ctx context.Context, signs map[string]string) {
	var me struct {
		Base string `json:"base_path"`
	}
	index := make(map[string]listedDownload, len(signs))
	if len(signs) > 0 && o.read(ctx, "/api/me", nil, &me, "") == nil &&
		strings.HasPrefix(me.Base, "/") && path.Clean(me.Base) == me.Base {
		for name, sign := range signs {
			prefix, exp, ok := strings.Cut(sign, ":")
			expires, err := strconv.ParseInt(exp, 10, 64)
			if !ok || prefix == "" || err != nil || expires < 0 {
				continue
			}
			u := url.URL{Path: path.Join("/d", me.Base, name), RawQuery: url.Values{"sign": {sign}}.Encode()}
			index[name] = listedDownload{address: o.origin + u.String(), expires: expires}
		}
	}
	o.linksMu.Lock()
	o.downloads = index
	o.linksMu.Unlock()
}

func (o *openList) listedURL(name string) string {
	o.linksMu.RLock()
	d := o.downloads[name]
	o.linksMu.RUnlock()
	if d.expires != 0 && d.expires <= time.Now().Unix()+30 {
		return ""
	}
	return d.address
}
