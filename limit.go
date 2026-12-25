package main

import (
	"context"
	"errors"
	"time"
)

// maxQueueWait is how long a request waits for a free processing slot.
const maxQueueWait = 10 * time.Second

var (
	errBusy        = errors.New("server busy")
	errRateLimited = errors.New("too many uploads")
)

// limiter lets a few uploads be processed at once and a limited number wait.
type limiter struct {
	admitted chan struct{} // running and waiting
	running  chan struct{}
}

func newLimiter(workers, queue int) *limiter {
	return &limiter{
		admitted: make(chan struct{}, workers+queue),
		running:  make(chan struct{}, workers),
	}
}

// admit reserves a place without waiting. Call leave when the request is done.
func (l *limiter) admit() (leave func(), err error) {
	select {
	case l.admitted <- struct{}{}:
		return func() { <-l.admitted }, nil
	default:
		return nil, errBusy
	}
}

// start waits for a free slot. Call done to hand it to the next request.
func (l *limiter) start(ctx context.Context) (done func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, maxQueueWait)
	defer cancel()
	select {
	case l.running <- struct{}{}:
		return func() { <-l.running }, nil
	case <-ctx.Done():
		return nil, errBusy
	}
}
