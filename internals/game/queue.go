package game

import "slices"

type pendingActionKind string

const (
	actionKindRemove pendingActionKind = "REMOVE"
	actionKindAdd    pendingActionKind = "ADD"
)

type pendingActionsResult[T comparable] map[pendingActionKind][]T

type pendingAction[T comparable] struct {
	kind  pendingActionKind
	value T
}

type pendingQueue[T comparable] struct {
	pending []pendingAction[T]
}

func (l *pendingQueue[T]) enqueue(action pendingAction[T]) bool {
	exists := slices.ContainsFunc(l.pending, func(existingAction pendingAction[T]) bool {
		return existingAction.kind == action.kind && existingAction.value == action.value
	})
	if !exists {
		l.pending = append(l.pending, action)
		return true
	}
	return false
}

func (l *pendingQueue[T]) evict() (evicted pendingActionsResult[T]) {
	if len(l.pending) == 0 {
		return nil
	}
	evicted = pendingActionsResult[T]{}
	kept := l.pending[:0]
	for _, pa := range kept {
		if _, ok := evicted[pa.kind]; !ok {
			evicted[pa.kind] = []T{pa.value}
			continue
		}
		evicted[pa.kind] = append(evicted[pa.kind], pa.value)
	}
	clear(l.pending)
	l.pending = l.pending[:0]
	return
}

func newPendingQueue[T comparable]() pendingQueue[T] {
	return pendingQueue[T]{
		pending: []pendingAction[T]{},
	}
}
