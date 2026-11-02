package model

import "errors"

var (
	// ErrNotFound indicates the requested entity does not exist.
	ErrNotFound = errors.New("resource not found")

	// ErrNoteNotFound indicates the note file was not found in the vault.
	ErrNoteNotFound = errors.New("note not found")

	// ErrConceptNotFound indicates the concept was not found.
	ErrConceptNotFound = errors.New("concept not found")

	// ErrQuestionNotFound indicates the question was not found.
	ErrQuestionNotFound = errors.New("question not found")

	// ErrAttemptNotFound indicates the review attempt does not exist.
	ErrAttemptNotFound = errors.New("attempt not found")

	// ErrVaultNotFound indicates the specified vault does not exist.
	ErrVaultNotFound = errors.New("vault not found")

	// ErrAttemptAlreadyEvaluated indicates an evaluation has already been finalized.
	ErrAttemptAlreadyEvaluated = errors.New("attempt has already been evaluated")

	// ErrInvalidState indicates an entity transition violates lifecycle constraints.
	ErrInvalidState = errors.New("invalid state transition")

	// ErrEmptyAudio indicates submitted audio data was 0 bytes.
	ErrEmptyAudio = errors.New("audio data is empty")

	// ErrActiveLease indicates the concept is currently checked out by a learner.
	ErrActiveLease = errors.New("concept is currently leased for practice")
)
