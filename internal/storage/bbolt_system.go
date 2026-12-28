package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
	"go.etcd.io/bbolt"
)

var (
	bucketSettings  = []byte("settings_bucket")
	bucketAuth      = []byte("auth_bucket")
	bucketTelemetry = []byte("telemetry_bucket")
	bucketMetadata  = []byte("metadata_bucket")
	bucketProjects  = []byte("projects_bucket")
)

// BBoltSystemStore implements shared.SystemStore using embedded bbolt.
type BBoltSystemStore struct {
	db       *bbolt.DB
	readOnly bool
}

// NewBBoltSystemStore initializes the system database with lock timeout fallback.
func NewBBoltSystemStore(dbPath string) (*BBoltSystemStore, error) {
	return newBBoltSystemStore(dbPath, false)
}

func newBBoltSystemStore(dbPath string, forceReadOnly bool) (*BBoltSystemStore, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0750); err != nil {
		return nil, err
	}

	readOnly := forceReadOnly
	var db *bbolt.DB
	var err error

	if readOnly {
		db, err = bbolt.Open(dbPath, 0666, &bbolt.Options{ReadOnly: true, Timeout: 1 * time.Second})
	} else {
		db, err = bbolt.Open(dbPath, 0600, &bbolt.Options{Timeout: 1 * time.Second})
		// We return the error directly so the caller can catch bbolt.ErrTimeout
		// and fail gracefully with a user-friendly message per PKS-026 (Pragmatic Fallback).
	}

	if err != nil {
		return nil, err
	}

	if !readOnly {
		// Initialize Logical Buckets
		err = db.Update(func(tx *bbolt.Tx) error {
			buckets := [][]byte{bucketSettings, bucketAuth, bucketTelemetry, bucketMetadata, bucketProjects}
			for _, b := range buckets {
				if _, err := tx.CreateBucketIfNotExists(b); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			_ = db.Close()
			return nil, err
		}
	}

	return &BBoltSystemStore{db: db, readOnly: readOnly}, nil
}

// DB returns the underlying bbolt.DB instance.
func (b *BBoltSystemStore) DB() *bbolt.DB {
	return b.db
}

func (b *BBoltSystemStore) GetSetting(ctx context.Context, key string) (string, error) {
	var val string
	err := b.db.View(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketSettings)
		if bucket == nil {
			return shared.ErrNotFound
		}
		v := bucket.Get([]byte(key))
		if v == nil {
			return shared.ErrNotFound
		}
		val = string(v)
		return nil
	})
	return val, err
}

func (b *BBoltSystemStore) SetSetting(ctx context.Context, key string, value string) error {
	if b.readOnly {
		return shared.ErrDatabaseLocked
	}
	return b.db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketSettings)
		if bucket == nil {
			return shared.ErrNotFound
		}
		return bucket.Put([]byte(key), []byte(value))
	})
}

func (b *BBoltSystemStore) SaveAuthToken(ctx context.Context, token string) error {
	if b.readOnly {
		return shared.ErrDatabaseLocked
	}
	return b.db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketAuth)
		if bucket == nil {
			return shared.ErrNotFound
		}
		return bucket.Put([]byte("jwt_token"), []byte(token))
	})
}

func (b *BBoltSystemStore) GetAuthToken(ctx context.Context) (string, error) {
	var val string
	err := b.db.View(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketAuth)
		if bucket == nil {
			return shared.ErrNotFound
		}
		v := bucket.Get([]byte("jwt_token"))
		if v == nil {
			return shared.ErrNotFound
		}
		val = string(v)
		return nil
	})
	return val, err
}

func (b *BBoltSystemStore) LogTelemetry(ctx context.Context, event string, data map[string]any) error {
	if b.readOnly {
		// Silently skip in read-only mode to prevent interrupting the developer workflow.
		return nil
	}
	return b.db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketTelemetry)
		if bucket == nil {
			return shared.ErrNotFound
		}

		payload, err := json.Marshal(data)
		if err != nil {
			return shared.ErrInvalidPayload
		}

		// Key by timestamp for chronologically ordered retrieval
		key := []byte(time.Now().UTC().Format(time.RFC3339Nano) + "_" + event)
		return bucket.Put(key, payload)
	})
}

func (b *BBoltSystemStore) GetTelemetryHistory(ctx context.Context, limit int) ([]map[string]any, error) {
	var results []map[string]any
	err := b.db.View(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketTelemetry)
		if bucket == nil {
			return shared.ErrNotFound
		}

		c := bucket.Cursor()
		count := 0
		// Iterate backwards from the newest log to get the most recent `limit` logs
		for k, v := c.Last(); k != nil && count < limit; k, v = c.Prev() {
			var data map[string]any
			dec := json.NewDecoder(bytes.NewReader(v))
			dec.UseNumber()
			if err := dec.Decode(&data); err == nil {
				results = append(results, data)
				count++
			}
		}
		return nil
	})

	// Since we got the newest first, reverse them to be in chronological order (oldest first)
	for i, j := 0, len(results)-1; i < j; i, j = i+1, j-1 {
		results[i], results[j] = results[j], results[i]
	}

	return results, err
}

func (b *BBoltSystemStore) SaveProject(ctx context.Context, name string, projectData []byte) error {
	if b.readOnly {
		return shared.ErrDatabaseLocked
	}
	return b.db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketProjects)
		if bucket == nil {
			return shared.ErrNotFound
		}
		return bucket.Put([]byte(name), projectData)
	})
}

func (b *BBoltSystemStore) GetProject(ctx context.Context, name string) ([]byte, error) {
	var val []byte
	err := b.db.View(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketProjects)
		if bucket == nil {
			return shared.ErrNotFound
		}
		v := bucket.Get([]byte(name))
		if v == nil {
			return shared.ErrNotFound
		}
		val = make([]byte, len(v))
		copy(val, v)
		return nil
	})
	return val, err
}

func (b *BBoltSystemStore) ListProjects(ctx context.Context) (map[string][]byte, error) {
	projects := make(map[string][]byte)
	err := b.db.View(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketProjects)
		if bucket == nil {
			return shared.ErrNotFound
		}
		return bucket.ForEach(func(k, v []byte) error {
			valCopy := make([]byte, len(v))
			copy(valCopy, v)
			projects[string(k)] = valCopy
			return nil
		})
	})
	return projects, err
}

func (b *BBoltSystemStore) DeleteProject(ctx context.Context, name string) error {
	if b.readOnly {
		return shared.ErrDatabaseLocked
	}
	return b.db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketProjects)
		if bucket == nil {
			return shared.ErrNotFound
		}
		return bucket.Delete([]byte(name))
	})
}

func (b *BBoltSystemStore) Close(ctx context.Context) error {
	return b.db.Close()
}
