package fetch

import "time"

func SetNow(f *Fetcher, now func() time.Time) {
	f.now = now
}
