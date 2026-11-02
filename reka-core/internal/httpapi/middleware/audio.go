package middleware

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-platform/telemetry"
)

const DefaultMaxAudioBytes int64 = 32 << 20

var errAudioCapacity = errors.New("audio admission full")

// AudioLimits admits before buffering and bounds both multipart envelopes and raw bodies.
func AudioLimits(maxBytes int64, global, perTenant int) func(http.Handler) http.Handler {
	return AudioLimitsWithDatabase(maxBytes, global, perTenant, nil)
}
func AudioLimitsWithDatabase(maxBytes int64, global, perTenant int, database db.Database) func(http.Handler) http.Handler {
	return audioLimitsWithLeaseInterval(maxBytes, global, perTenant, database, 10*time.Second)
}

// The renewal interval is injected privately so integration tests can exercise
// lease loss without waiting for the production heartbeat.
func audioLimitsWithLeaseInterval(maxBytes int64, global, perTenant int, database db.Database, renewInterval time.Duration) func(http.Handler) http.Handler {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxAudioBytes
	}
	if global <= 0 {
		global = 2
	}
	if perTenant <= 0 {
		perTenant = 1
	}
	var mu sync.Mutex
	active := 0
	tenants := map[string]int{}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			if r.Method != "POST" || !(path == "/api/v1/audio/transcribe" || (strings.HasPrefix(path, "/api/v1/attempts/") && strings.HasSuffix(path, "/audio"))) {
				next.ServeHTTP(w, r)
				return
			}
			user, ok := UserFromContext(r.Context())
			if !ok || user.ID == "" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if database != nil {
				leaseCtx, release, err := acquireAudioLease(r.Context(), database, user.ID, global, perTenant, renewInterval)
				if err != nil {
					w.Header().Set("Retry-After", "2")
					if errors.Is(err, errAudioCapacity) {
						telemetry.Event(r.Context(), "audio.rejected")
						http.Error(w, "audio capacity exhausted", http.StatusTooManyRequests)
					} else {
						telemetry.Event(r.Context(), "audio.admission_failure")
						http.Error(w, "audio admission unavailable", http.StatusServiceUnavailable)
					}
					return
				}
				defer release()
				r = r.WithContext(leaseCtx)
			}
			mu.Lock()
			if active >= global || tenants[user.ID] >= perTenant {
				mu.Unlock()
				telemetry.Event(r.Context(), "audio.rejected")
				w.Header().Set("Retry-After", "2")
				http.Error(w, "audio capacity exhausted", http.StatusTooManyRequests)
				return
			}
			active++
			telemetry.Audio(r.Context(), int64(active), int64(global))
			tenants[user.ID]++
			mu.Unlock()
			defer func() {
				mu.Lock()
				active--
				telemetry.Audio(r.Context(), int64(active), int64(global))
				tenants[user.ID]--
				if tenants[user.ID] == 0 {
					delete(tenants, user.ID)
				}
				mu.Unlock()
			}()
			if r.ContentLength > maxBytes {
				http.Error(w, "audio payload too large", http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			controller := http.NewResponseController(w)
			_ = controller.SetReadDeadline(time.Now().Add(60 * time.Second))
			defer controller.SetReadDeadline(time.Time{})
			ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
			defer cancel()
			readDone := make(chan struct{})
			watchDone := make(chan struct{})
			defer func() { close(readDone); <-watchDone }()
			go func() {
				defer close(watchDone)
				select {
				case <-readDone:
					return
				case <-ctx.Done():
					_ = controller.SetReadDeadline(time.Now())
					_ = r.Body.Close()
				}
			}()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// Fleet leases fence all replicas through a short database advisory lock.
func acquireAudioLease(ctx context.Context, database db.Database, user string, global, tenant int, renewInterval time.Duration) (context.Context, func(), error) {
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return ctx, func() {}, err
	}
	id := hex.EncodeToString(nonce[:])
	admissionCtx, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	err := database.WriteTx(admissionCtx, func(tx *sql.Tx) error {
		if _, e := tx.ExecContext(admissionCtx, `SELECT pg_advisory_xact_lock(1380272962)`); e != nil {
			return e
		}
		now := time.Now().UnixMilli()
		if _, e := tx.ExecContext(admissionCtx, `DELETE FROM audio_admission_leases WHERE expires_at<=$1`, now); e != nil {
			return e
		}
		var all, own int
		if e := tx.QueryRowContext(admissionCtx, `SELECT COUNT(*),COUNT(*) FILTER(WHERE user_id=$1) FROM audio_admission_leases`, user).Scan(&all, &own); e != nil {
			return e
		}
		if all >= global || own >= tenant {
			return errAudioCapacity
		}
		_, e := tx.ExecContext(admissionCtx, `INSERT INTO audio_admission_leases(lease_id,user_id,expires_at) VALUES($1,$2,$3)`, id, user, now+30000)
		return e
	})
	if err != nil {
		return ctx, func() {}, err
	}
	leaseCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(renewInterval)
		defer ticker.Stop()
		for {
			select {
			case <-leaseCtx.Done():
				return
			case <-ticker.C:
				now := time.Now().UnixMilli()
				heartbeat, stop := context.WithTimeout(leaseCtx, 3*time.Second)
				res, e := database.Writer().ExecContext(heartbeat, `UPDATE audio_admission_leases SET expires_at=$1 WHERE lease_id=$2 AND expires_at>$3`, now+30000, id, now)
				stop()
				if e != nil {
					cancel()
					return
				}
				n, e := res.RowsAffected()
				if e != nil || n != 1 {
					cancel()
					return
				}
			}
		}
	}()
	release := func() {
		cancel()
		<-done
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer stop()
		_, _ = database.Writer().ExecContext(cleanup, `DELETE FROM audio_admission_leases WHERE lease_id=$1`, id)
	}
	return leaseCtx, release, nil
}
