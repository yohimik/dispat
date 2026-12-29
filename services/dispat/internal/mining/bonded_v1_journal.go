//go:build !tinygo

package mining

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
	"github.com/yohimik/kit/pkg/clock"
	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/nacl/box"
)

// The private attempt can hold both the encrypted output and its signed delivery packet.
const maxV1JournalBytes = 2 * maxEvidenceBytes

var (
	errV1Journal          = errors.New("Sonic V1 private exchange journal is unavailable")
	errV1ResultKey        = errors.New("Sonic V1 result key is unavailable for this offer")
	errV1ExchangeMismatch = errors.New("Sonic V1 exchange evidence does not match the admission")
)

type v1JobRef struct {
	ChainID     uint64
	Genesis     [32]byte
	Version     uint16
	Marketplace [20]byte
	JobID       [32]byte
}

func (job v1JobRef) isValid() bool {
	return job.ChainID > 0 && job.Version == 1 && job.Genesis != ([32]byte{}) &&
		job.Marketplace != ([20]byte{}) && job.JobID != ([32]byte{})
}

type v1OfferKey struct {
	Job   v1JobRef
	Offer [32]byte
}

type v1AttemptKey struct {
	Offer      v1OfferKey
	Miner      [20]byte
	Generation uint64
}

type v1Offer struct {
	Key  v1OfferKey
	Work Work
}

type v1DeliveryWindow struct {
	Offer    v1OfferKey
	Deadline time.Time
}

type v1StoredResultKey struct {
	Offer  v1OfferKey
	Secret []byte
}

type v1Journal struct {
	root      string
	scheduler clock.Schedulerx
}

func v1OfferIdentity(job v1JobRef, work Work) (v1OfferKey, error) {
	if !job.isValid() || work.ID == "" || work.JobID != "0x"+hex.EncodeToString(job.JobID[:]) || !work.Terms.IsBonded {
		return v1OfferKey{}, errV1ExchangeMismatch
	}
	work.Recipient = [32]byte{}
	digest, err := v1Hash("dispat/mining/offer/v1", work)
	return v1OfferKey{Job: job, Offer: digest}, err
}

func v1Hash(domain string, value any) ([32]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return [32]byte{}, errV1ExchangeMismatch
	}
	return sha256.Sum256(append([]byte(domain+"\x00"), data...)), nil
}

func (j v1Journal) withFile(ctx context.Context, key any, run func(string) error) error {
	if j.root == "" {
		return errV1Journal
	}
	root, err := os.Lstat(j.root)
	if err != nil || !root.IsDir() || root.Mode().Perm()&0077 != 0 {
		return errV1Journal
	}
	dir := filepath.Join(j.root, "v1-exchange")
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return errV1Journal
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return errV1Journal
	}
	if err := v1Sync(j.root); err != nil {
		return err
	}
	hash, err := v1Hash("dispat/mining/journal/v1", key)
	if err != nil {
		return err
	}
	prefix := filepath.Join(dir, hex.EncodeToString(hash[:]))
	lock, err := fsx.OpenLockFile(prefix+".lock", 0600)
	if err != nil {
		return errV1Journal
	}
	defer lock.Close()
	if err := fsx.LockExclusive(ctx, j.scheduler, lock); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errV1Journal
	}
	return run(prefix)
}

func v1Sync(dir string) error {
	file, err := os.Open(dir)
	if err != nil {
		return errV1Journal
	}
	defer file.Close()
	if err := file.Sync(); err != nil {
		return errV1Journal
	}
	return nil
}

func v1Write(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil || len(data) > maxV1JournalBytes {
		return errV1Journal
	}
	if err := fsx.WriteFileAtomic(path, data, 0600); err != nil {
		return errV1Journal
	}
	return v1Sync(filepath.Dir(path))
}

func v1Read(path string, value any) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > maxV1JournalBytes {
		return false, errV1Journal
	}
	file, err := os.Open(path)
	if err != nil {
		return false, errV1Journal
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxV1JournalBytes+1))
	if err != nil || len(data) > maxV1JournalBytes || json.Unmarshal(data, value) != nil {
		return false, errV1Journal
	}
	return true, nil
}

func v1Delete(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errV1Journal
	}
	return v1Sync(filepath.Dir(path))
}

// prepareOffer holds the private offer lock through key persistence and the immutable offer write. An existing
// offer cannot acquire a different key. Publishing the signed work is a separate, later operation.
func (j v1Journal) prepareOffer(ctx context.Context, job v1JobRef, work Work) (v1Offer, error) {
	key, err := v1OfferIdentity(job, work)
	if err != nil {
		return v1Offer{}, err
	}
	var offer v1Offer
	err = j.withFile(ctx, key, func(base string) error {
		if err := v1ClearKeyTemps(base); err != nil {
			return err
		}
		present, err := v1Read(base+".offer", &offer)
		if err != nil {
			return err
		}
		if present {
			if offer.Key != key || !offer.isValid() || (work.Recipient != ([32]byte{}) && work.Recipient != offer.Work.Recipient) {
				return errV1ExchangeMismatch
			}
			if _, err := j.openResultWindow(base, key); err != nil {
				return err
			}
			_, err := v1ReadResultKey(base+".key", offer)
			return err
		}
		if work.Recipient != ([32]byte{}) {
			return errV1ResultKey
		}
		if _, err := os.Lstat(base + ".key"); !errors.Is(err, os.ErrNotExist) {
			return errV1ResultKey
		}
		public, secret, err := box.GenerateKey(rand.Reader)
		if err != nil {
			return errV1ResultKey
		}
		work.Recipient = *public
		offer = v1Offer{Key: key, Work: work}
		// The offer marker precedes the key. A restart can never bless a key without its original marker.
		if err := v1Write(base+".offer", offer); err != nil {
			return err
		}
		return v1Write(base+".key", v1StoredResultKey{Offer: key, Secret: secret[:]})
	})
	if err != nil {
		return v1Offer{}, err
	}
	return offer, nil
}

func (offer v1Offer) isValid() bool {
	key, err := v1OfferIdentity(offer.Key.Job, offer.Work)
	return err == nil && key == offer.Key && offer.Work.Recipient != ([32]byte{})
}

func v1Recipient(secret [32]byte) ([32]byte, error) {
	if secret == ([32]byte{}) {
		return [32]byte{}, errV1ResultKey
	}
	public, err := curve25519.X25519(secret[:], curve25519.Basepoint)
	if err != nil {
		return [32]byte{}, errV1ResultKey
	}
	return [32]byte(public), nil
}

func v1ReadResultKey(path string, offer v1Offer) ([32]byte, error) {
	var record v1StoredResultKey
	found, err := v1Read(path, &record)
	if err != nil || !found || len(record.Secret) != 32 || record.Offer != offer.Key {
		return [32]byte{}, errV1ResultKey
	}
	secret := [32]byte(record.Secret)
	public, err := v1Recipient(secret)
	if err != nil || public != offer.Work.Recipient {
		return [32]byte{}, errV1ResultKey
	}
	return secret, nil
}

// v1ClearKeyTemps is called with the exact offer's lock held. An interrupted atomic write can leave a private
// temporary file containing its key. The match is limited to that offer's known filename and temp suffix.
func v1ClearKeyTemps(base string) error {
	dir := filepath.Dir(base)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errV1Journal
	}
	prefix := filepath.Base(base) + ".key.tmp-"
	changed := false
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		if entry.IsDir() || os.Remove(filepath.Join(dir, entry.Name())) != nil {
			return errV1Journal
		}
		changed = true
	}
	if changed {
		return v1Sync(dir)
	}
	return nil
}

func (j v1Journal) withResultOffer(ctx context.Context, offer v1Offer, run func(string) error) error {
	if !offer.isValid() {
		return errV1ExchangeMismatch
	}
	return j.withFile(ctx, offer.Key, func(base string) error {
		var stored v1Offer
		found, err := v1Read(base+".offer", &stored)
		if err != nil {
			return err
		}
		if !found || stored.Key != offer.Key || !stored.isValid() || stored.Work.Recipient != offer.Work.Recipient {
			return errV1ResultKey
		}
		if err := v1ClearKeyTemps(base); err != nil {
			return err
		}
		return run(base)
	})
}

// openResultWindow checks the original delivery deadline and erases an expired key. Call it with the offer lock.
func (j v1Journal) openResultWindow(base string, key v1OfferKey) (time.Time, error) {
	var window v1DeliveryWindow
	found, err := v1Read(base+".delivery", &window)
	if err != nil || !found {
		return time.Time{}, err
	}
	if window.Offer != key || window.Deadline.IsZero() {
		return time.Time{}, errV1Journal
	}
	if !j.scheduler.Now().Before(window.Deadline) {
		if err := v1Delete(base + ".key"); err != nil {
			return time.Time{}, err
		}
		return time.Time{}, errV1DeliveryExpired
	}
	return window.Deadline, nil
}

// resultWindow persists the first terminal observation's deadline before waiting on Git. Every restart uses it.
func (j v1Journal) resultWindow(ctx context.Context, offer v1Offer, terminal bool) (time.Time, error) {
	var deadline time.Time
	err := j.withResultOffer(ctx, offer, func(base string) error {
		var err error
		deadline, err = j.openResultWindow(base, offer.Key)
		if err != nil || !deadline.IsZero() || !terminal {
			return err
		}
		deadline = j.scheduler.Now().UTC().Add(graced(deliveryTimeout))
		return v1Write(base+".delivery", v1DeliveryWindow{Offer: offer.Key, Deadline: deadline})
	})
	return deadline, err
}

func (j v1Journal) withDeliveryKey(ctx context.Context, offer v1Offer, use func([32]byte, string) error) error {
	return j.withResultOffer(ctx, offer, func(base string) error {
		deadline, err := j.openResultWindow(base, offer.Key)
		if err != nil {
			return err
		}
		if deadline.IsZero() {
			return errV1DeliveryPending
		}
		secret, err := v1ReadResultKey(base+".key", offer)
		if err != nil {
			return err
		}
		return use(secret, base+".key")
	})
}

func (j v1Journal) loadDeliveryKey(ctx context.Context, offer v1Offer) ([32]byte, error) {
	var secret [32]byte
	err := j.withDeliveryKey(ctx, offer, func(value [32]byte, _ string) error {
		secret = value
		return nil
	})
	return secret, err
}

// finishDelivery serializes storage and cleanup against another coordinator using this offer. The storage
// boundary is durable and idempotent by offer, so retrying after a crash at the unlink boundary is safe.
func (j v1Journal) finishDelivery(ctx context.Context, offer v1Offer, store func() error) error {
	return j.withDeliveryKey(ctx, offer, func(_ [32]byte, keyPath string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := store(); err != nil {
			return errV1ResultStore
		}
		return v1Delete(keyPath)
	})
}

// retireOffer requires a caller that has reconciled the offer as retired without activation. Once delivery
// opened, its stored lifetime governs and retirement cannot consume its live key.
func (j v1Journal) retireOffer(ctx context.Context, key v1OfferKey) error {
	if !key.Job.isValid() || key.Offer == ([32]byte{}) {
		return errV1ExchangeMismatch
	}
	return j.withFile(ctx, key, func(base string) error {
		if err := v1ClearKeyTemps(base); err != nil {
			return err
		}
		deadline, err := j.openResultWindow(base, key)
		if errors.Is(err, errV1DeliveryExpired) {
			return nil
		}
		if err != nil {
			return err
		}
		if !deadline.IsZero() {
			return errV1ExchangeMismatch
		}
		return v1Delete(base + ".key")
	})
}
