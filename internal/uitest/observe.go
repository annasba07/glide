package uitest

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Observe keeps each generated state on screen until the external observer
// has seen it. It never subtracts the synchronization time from a sample.
func Observe(parent context.Context,
	sample func(context.Context, int, int, int, int, chan<- Strip) ([]Strip, error),
	report func([]Strip, error),
) http.Handler {
	ctx, stop := context.WithCancel(parent)
	var once sync.Once
	seen := make(chan Strip)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("X-Practice") != "1" {
			http.Error(w, "test only", http.StatusForbidden)
			return
		}
		q := r.URL.Query()
		w.Header().Set("Cache-Control", "no-store")
		if q.Has("stop") {
			stop()
		} else if target := q.Get("target"); target != "" {
			// Prevent resets from overtaking the observation of a slow
			// update. The timing uses the first matching sample collected
			// since the click, including samples before this request.
			requested := time.Now().UnixMicro()
			wait, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			for {
				select {
				case <-wait.Done():
					fmt.Println("Strip error: timed out looking for", target)
					http.Error(w, "no matching pixels for "+target, http.StatusRequestTimeout)
					return
				case f := <-seen:
					if f.Start >= requested && f.Shows(target) {
						w.Header().Set("Content-Type", "text/plain")
						stamp := f.End
						if target == "before" {
							stamp = f.Start
						}
						_, _ = fmt.Fprint(w, stamp)
						return
					}
				}
			}
		} else {
			once.Do(func() {
				get := func(key string) int { n, _ := strconv.ParseInt(q.Get(key), 10, 16); return int(n) }
				x, y, step, height := get("x"), get("y"), get("step"), get("height")
				go func() {
					report(sample(ctx, x, y, step, height, seen))
				}()
			})
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok"))
	})
}
