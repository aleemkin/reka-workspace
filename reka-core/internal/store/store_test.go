// Package store_test tests the unified Store, TxStore transaction isolation, and domain repositories.
package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/store"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func setupTestStore(t *testing.T) store.Store {
	t.Helper()
	return store.New(testdb.Open(t))
}

func TestStoreInitializationAndAccessors(t *testing.T) {
	st := setupTestStore(t)

	if st.DB() == nil {
		t.Fatal("expected non-nil DB handle")
	}
	if st.Vaults() == nil {
		t.Fatal("expected non-nil Vaults repo")
	}
	if st.Cards() == nil || st.Notes() == nil {
		t.Fatal("expected non-nil Cards/Notes repo")
	}
	if st.Concepts() == nil {
		t.Fatal("expected non-nil Concepts repo")
	}
	if st.Questions() == nil || st.Prompts() == nil {
		t.Fatal("expected non-nil Questions/Prompts repo")
	}
	if st.Attempts() == nil {
		t.Fatal("expected non-nil Attempts repo")
	}
	if st.Evaluations() == nil {
		t.Fatal("expected non-nil Evaluations repo")
	}
	if st.ReviewLogs() == nil {
		t.Fatal("expected non-nil ReviewLogs repo")
	}
	if st.Practice() == nil {
		t.Fatal("expected non-nil Practice repo")
	}
	if st.Jobs() == nil {
		t.Fatal("expected non-nil Jobs repo")
	}
	if st.Flags() == nil {
		t.Fatal("expected non-nil Flags repo")
	}
}

func TestStoreWriteTxCommit(t *testing.T) {
	st := setupTestStore(t)
	ctx := context.Background()

	now := time.Now().UTC().UnixMilli()

	// Perform multi-repo atomic mutation inside WriteTx
	err := st.WriteTx(ctx, func(tx store.TxStore) error {
		if tx.Tx() == nil {
			return errors.New("expected non-nil tx handle")
		}

		if err := tx.Vaults().UpsertVault(ctx, "v_tx_1", "Tx Vault", now); err != nil {
			return err
		}

		card := &knowledge.Card{
			ID:             "c_tx_1",
			VaultID:        "v_tx_1",
			Path:           "Notes/Math.md",
			Title:          "Math",
			Lifecycle:      "active",
			Enrolled:       true,
			KnowledgeState: "unseen",
			Importance:     "core",
			LastSeenAt:     now,
			UpdatedAt:      now,
		}
		if err := tx.Cards().UpsertCard(ctx, card); err != nil {
			return err
		}

		concept := &cognitive.Concept{
			ID:        "cp_tx_1",
			CardID:    "c_tx_1",
			Key:       "calculus",
			Status:    "active",
			Position:  1,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := tx.Concepts().UpsertConcept(ctx, concept); err != nil {
			return err
		}

		question := &curriculum.Question{
			ID:               "q_tx_1",
			VaultID:          "v_tx_1",
			PrimaryConceptID: "cp_tx_1",
			QType:            "explain",
			Status:           "active",
			CreatedAt:        now,
		}
		// Notice: QuestionRepo inside transaction must not deadlock!
		if err := tx.Questions().InsertQuestion(ctx, question); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		t.Fatalf("WriteTx commit failed: %v", err)
	}

	// Verify all mutations persisted
	v, err := st.Vaults().GetVault(ctx, "v_tx_1")
	if err != nil || v == nil || v.Name != "Tx Vault" {
		t.Fatalf("vault not persisted correctly: %v", err)
	}

	c, err := st.Cards().GetCardByID(ctx, "c_tx_1")
	if err != nil || c == nil || c.Title != "Math" {
		t.Fatalf("card not persisted correctly: %v", err)
	}

	cp, err := st.Concepts().GetConceptByID(ctx, "cp_tx_1")
	if err != nil || cp == nil || cp.Key != "calculus" {
		t.Fatalf("concept not persisted correctly: %v", err)
	}

	q, err := st.Questions().GetQuestionByID(ctx, "q_tx_1")
	if err != nil || q == nil || q.QType != "explain" {
		t.Fatalf("question not persisted correctly: %v", err)
	}
}

func TestStoreWriteTxRollback(t *testing.T) {
	st := setupTestStore(t)
	ctx := context.Background()

	now := time.Now().UTC().UnixMilli()
	testErr := errors.New("simulated failure")

	err := st.WriteTx(ctx, func(tx store.TxStore) error {
		if err := tx.Vaults().UpsertVault(ctx, "v_fail_1", "Fail Vault", now); err != nil {
			return err
		}
		return testErr
	})
	if !errors.Is(err, testErr) {
		t.Fatalf("expected testErr, got %v", err)
	}

	// Verify vault was rolled back and does not exist
	v, err := st.Vaults().GetVault(ctx, "v_fail_1")
	if err == nil || v != nil {
		t.Fatalf("expected vault to be rolled back, but found: %+v", v)
	}
}

func TestStoreReadTx(t *testing.T) {
	st := setupTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().UnixMilli()

	_ = st.Vaults().UpsertVault(ctx, "v_read_1", "Read Vault", now)

	err := st.ReadTx(ctx, func(tx store.TxStore) error {
		v, err := tx.Vaults().GetVault(ctx, "v_read_1")
		if err != nil {
			return err
		}
		if v.Name != "Read Vault" {
			return errors.New("unexpected vault name")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ReadTx failed: %v", err)
	}
}

func TestTxStoreBindsRawExecutor(t *testing.T) {
	st := setupTestStore(t)
	ctx := context.Background()
	if err := st.WriteTx(ctx, func(tx store.TxStore) error {
		_, err := tx.Tx().ExecContext(ctx, "INSERT INTO vaults(id,name,created_at) VALUES($1,$2,$3)", "raw-executor", "Bound SQL", int64(1))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReadTx(ctx, func(tx store.TxStore) error {
		var name string
		if err := tx.Tx().QueryRowContext(ctx, "SELECT name FROM vaults WHERE id=$1", "raw-executor").Scan(&name); err != nil {
			return err
		}
		if name != "Bound SQL" {
			t.Fatalf("unexpected name %q", name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
