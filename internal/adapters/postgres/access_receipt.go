package postgres

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A database backup contains neither grant tokens nor recovery keys. The
// incoming bearer is a random 256-bit grant. Never derive from its verifier.
func pickupCipher(token string) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, []byte(token), nil, "WuMode business pickup v1", 32)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func pickupBinding(w, d, anchor, receipt uuid.UUID) []byte {
	return []byte(w.String() + "/" + d.String() + "/" + anchor.String() + "/" + receipt.String())
}

func (g Grants) sealPickup(ctx context.Context, tx pgx.Tx, token string, anchor uuid.UUID, b *DeviceBundle) error {
	aead, err := pickupCipher(token)
	if err != nil {
		return err
	}
	b.Receipt = uuid.New()
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	defer clear(raw)
	sealed := aead.Seal(nil, nil, raw, pickupBinding(g.Workspace, b.Device, anchor, b.Receipt))
	_, err = tx.Exec(ctx, "INSERT INTO business_pickup(workspace_id,device,anchor,receipt,sealed) VALUES($1,$2,$3,$4,$5)", g.Workspace, b.Device, anchor, b.Receipt, sealed)
	return err
}

func (g Grants) recoverPickup(ctx context.Context, tx pgx.Tx, token string, anchor uuid.UUID, b *DeviceBundle) (bool, error) {
	w, d := g.Workspace, b.Device
	var receipt uuid.UUID
	var sealed []byte
	err := tx.QueryRow(ctx, "SELECT receipt,sealed FROM business_pickup WHERE workspace_id=$1 AND device=$2 AND anchor=$3 FOR UPDATE", w, d, anchor).Scan(&receipt, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	aead, err := pickupCipher(token)
	if err != nil {
		return false, err
	}
	raw, err := aead.Open(nil, nil, sealed, pickupBinding(w, d, anchor, receipt))
	if err != nil {
		return false, err
	}
	defer clear(raw)
	if json.Unmarshal(raw, b) != nil || b.Receipt != receipt || b.Device != d {
		return false, ErrGrant
	}
	// Owner actions since issue always win over an old response. Never replay
	// a revoked project, a rotated product token or a disconnected Vault.
	for project, secret := range b.Hub {
		digest, err := g.Keys.Digest(secret)
		if err != nil {
			return false, err
		}
		var live bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1"+liveConsent+" AND g.verifier=$4)", w, d, project, digest[:]).Scan(&live); err != nil {
			return false, err
		}
		if !live {
			delete(b.Hub, project)
			delete(b.Memory, project)
		}
	}
	for project, secret := range b.Memory {
		digest := sha256.Sum256([]byte(secret))
		var live bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1"+liveConsent+" AND c.memory_hash=$4)", w, d, project, digest[:]).Scan(&live); err != nil {
			return false, err
		}
		if !live {
			delete(b.Memory, project)
		}
	}
	if b.Vault != "" {
		digest := sha256.Sum256([]byte(b.Vault))
		var live bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM vault_pairs WHERE workspace_id=$1 AND device=$2 AND token_hash=$3 AND NOT revoked AND expires>clock_timestamp())", w, d, digest[:]).Scan(&live); err != nil {
			return false, err
		}
		if !live {
			b.Vault = ""
		}
	}
	return true, nil
}
