package fastpick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"regexp"
	"runtime"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// StremioUI refreshes the stream list in the Stremio app, so a better pick found after the first answer shows up
// without reopening the title. Stremio's WebView is started with a local debug port (EnableRefreshSetting); its page
// exposes `core`, and Unload + Load of the details view makes Stremio ask every add-on again.
type StremioUI struct {
	DebugURL string
	Timeout  time.Duration
	Log      func(Entry)
	mu       sync.Mutex
	checked  time.Time
	ok       bool
	logged   map[string]string // last entry logged of each type (the same problem is logged once)
}

func NewStremioUI(log func(Entry)) *StremioUI {
	return &StremioUI{DebugURL: "http://127.0.0.1:9223", Timeout: 4 * time.Second, Log: log, logged: map[string]string{}}
}

// Reachable: whether the app can be refreshed (its debug port answers). Remembered for a few seconds.
func (u *StremioUI) Reachable() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if time.Since(u.checked) < 5*time.Second {
		return u.ok
	}
	var v any
	u.ok = getJSON(context.Background(), u.DebugURL+"/json/version", 500*time.Millisecond, &v) == nil
	u.checked = time.Now()
	return u.ok
}

// OffReason: what to do so the list can be refreshed, when it cannot although the Stremio app is open, or "". A
// Stremio update can drop the setting that opens its debug port: it is put back here, and works from Stremio's next
// start. Where only an administrator may change it, setup asks Windows for that.
// (Other options set for Stremio in that setting are kept.)
func (u *StremioUI) OffReason() string {
	if runtime.GOOS != "windows" || u.Reachable() {
		return ""
	}
	pids := processes()[stremioApp]
	if len(pids) == 0 {
		return ""
	}
	_, err := EnableRefreshSetting()
	// (what is needed to tell why: whether the setting is there, why it could not be written, which Stremio runs)
	u.logOnce(Entry{"type": "refresh-off", "setting": RefreshSetting(), "settingErr": errString(err), "stremio": processPath(pids[0])})
	if errors.Is(err, fs.ErrPermission) {
		return "Run FastPick's setup again and click Yes when Windows asks"
	}
	return "Restart Stremio to turn it back on"
}

// Refresh reloads the list only if that title's details page is what Stremio is showing. Returns what happened.
func (u *StremioUI) Refresh(typ, id string) string {
	return u.run(fmt.Sprintf(`(async () => {
      if (!location.hash.startsWith('#/detail/')) return 'not on a details page';
      const sel = (await core.getState('meta_details')).selected;
      if (!sel?.streamPath || sel.streamPath.type !== %s || sel.streamPath.id !== %s) return 'showing another title';
      core.dispatch({ action: 'Unload' }, 'meta_details');
      core.dispatch({ action: 'Load', args: { model: 'MetaDetails', args: sel } }, 'meta_details');
      return 'refreshed';
    })()`, jsString(typ), jsString(id)))
}

// Showing: whether the app shows this title's page right now: true/false, or nil when it cannot tell.
func (u *StremioUI) Showing(typ, id string) *bool {
	r := u.run(fmt.Sprintf(`(async () => {
      if (!location.hash.startsWith('#/detail/')) return 'no';
      const p = (await core.getState('meta_details')).selected?.streamPath;
      return p && p.type === %s && p.id === %s ? 'yes' : 'no';
    })()`, jsString(typ), jsString(id)))
	yes, no := true, false
	switch r {
	case "yes":
		return &yes
	case "no":
		return &no
	}
	return nil
}

// Addons: manifest links of the stream add-ons installed in the app (FastPick itself left out), or nil when it cannot
// tell. Stremio keeps your profile, add-ons included, in its page's storage.
func (u *StremioUI) Addons() []string {
	if !u.Reachable() {
		return nil
	}
	r := u.run(`(() => {
      const p = JSON.parse(localStorage.getItem('profile') || 'null');
      if (!Array.isArray(p?.addons)) return 'no profile';
      return JSON.stringify(p.addons.filter((a) => a.manifest?.id !== 'local.fastpick' &&
        (a.manifest?.resources || []).some((r) => (r?.name || r) === 'stream')).map((a) => a.transportUrl));
    })()`)
	var links []string
	if json.Unmarshal([]byte(r), &links) != nil {
		u.logOnce(Entry{"type": "addons", "err": "could not read the add-ons installed in Stremio: " + r})
		return nil
	}
	return links
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// only Stremio's own page (web.stremio.com in the desktop app)
var stremioPage = regexp.MustCompile(`(?i)^https://([a-z0-9-]+\.)*(stremio\.com|strem\.io)/`)

func (u *StremioUI) run(expression string) string {
	var targets []struct {
		Type, URL            string
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if getJSON(context.Background(), u.DebugURL+"/json/list", u.Timeout, &targets) != nil {
		return "Stremio debug port not reachable"
	}
	for _, t := range targets {
		if t.Type == "page" && stremioPage.MatchString(t.URL) {
			return u.evaluate(t.WebSocketDebuggerURL, expression)
		}
	}
	return "no Stremio page"
}

func (u *StremioUI) evaluate(wsURL, expression string) string {
	ctx, cancel := context.WithTimeout(context.Background(), u.Timeout)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPClient: http.DefaultClient})
	if err != nil {
		if ctx.Err() != nil {
			return "timed out"
		}
		return "connection failed"
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 20)
	req, _ := json.Marshal(map[string]any{"id": 1, "method": "Runtime.evaluate",
		"params": map[string]any{"expression": expression, "awaitPromise": true, "returnByValue": true}})
	if ws.Write(ctx, websocket.MessageText, req) != nil {
		return "connection failed"
	}
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return "timed out"
			}
			return "connection failed"
		}
		var m struct {
			ID     int `json:"id"`
			Result struct {
				Result struct {
					Value any `json:"value"`
				} `json:"result"`
			} `json:"result"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &m) != nil || m.ID != 1 {
			continue
		}
		if s, ok := m.Result.Result.Value.(string); ok {
			return s
		}
		if m.Error != nil {
			return m.Error.Message
		}
		return "no result"
	}
}

// logOnce logs e unless the last entry of its type said the same (these are checked on every request).
func (u *StremioUI) logOnce(e Entry) {
	b, _ := json.Marshal(e)
	u.mu.Lock()
	same := u.logged[e["type"].(string)] == string(b)
	u.logged[e["type"].(string)] = string(b)
	u.mu.Unlock()
	if !same && u.Log != nil {
		u.Log(e)
	}
}
