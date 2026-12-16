package game

import "log"

type betweenTurns struct {
	pending []func()
}

func (b betweenTurns) apply() {
	for _, pendingFunc := range b.pending {
		func() {
			log.Println("applying between turns func")
			pendingFunc()
		}()

	}
	b.pending = nil
}

func (b betweenTurns) register(cb func()) {
	b.pending = append(b.pending, cb)
}
