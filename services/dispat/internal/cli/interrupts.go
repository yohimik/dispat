package cli

import (
	"context"
	"os"
	"sync"
	"syscall"

	"github.com/yohimik/kit/pkg/graceful"
)

const (
	// isRepeatedInterruptIgnored keeps a second Ctrl-C from ending a command
	// that is already stopping, so its cleanup and records still finish.
	isRepeatedInterruptIgnored = true
	// receivedSignalCauseSuffix completes the cause os/signal.NotifyContext
	// gives the context it ends, such as "interrupt signal received".
	receivedSignalCauseSuffix = " signal received"
)

// processInterrupts is the one SIGINT and SIGTERM subscription of a dispat
// process. It listens from the first interruptible context a command asks for,
// not from process start, so a Ctrl-C that lands before a command reaches its
// work still ends the process the default way. close gives both signals their
// default action back.
type processInterrupts struct {
	mu           sync.Mutex
	subscription *graceful.Subscription
}

// interruptibleContext is canceled by the first SIGINT or SIGTERM; every later
// one is swallowed until close. The caller defers the returned stop.
//
// kit ends its context with graceful.ErrSoftShutdown, which is not
// context.Canceled and names no signal. net/http returns a request context's
// cause as the request's error, and dispat classifies an interrupted step with
// errors.Is(err, context.Canceled), so the context handed out carries the cause
// signal.NotifyContext gave instead.
func (p *processInterrupts) interruptibleContext() (context.Context, context.CancelFunc) {
	subscription := p.listen()
	soft, release := graceful.WithSoftShutdown(context.Background(), subscription)
	ctx, cancel := context.WithCancelCause(context.Background())
	stopRelay := context.AfterFunc(soft, func() { cancel(newReceivedSignalCause(subscription)) })
	return ctx, func() {
		stopRelay()
		release()
		cancel(nil)
	}
}

// listen starts the subscription on first use. Nothing asks for an
// interruptible context after close.
func (p *processInterrupts) listen() *graceful.Subscription {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.subscription == nil {
		p.subscription = graceful.NewSubscription(context.Background(), graceful.Options{
			OverrideSettings: graceful.Settings{IsRepeatIgnored: isRepeatedInterruptIgnored},
		})
	}
	return p.subscription
}

// close stops listening. A process that never asked for an interruptible
// context has nothing to stop.
func (p *processInterrupts) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.subscription != nil {
		p.subscription.Close()
	}
}

// receivedSignalCause is the error signal.NotifyContext cancels its context
// with: it names the signal and reads as context.Canceled to errors.Is.
type receivedSignalCause string

func newReceivedSignalCause(subscription graceful.Subscriptionx) receivedSignalCause {
	return receivedSignalCause(firstReceivedSignal(subscription).String() + receivedSignalCauseSuffix)
}

func (c receivedSignalCause) Error() string { return string(c) }

func (c receivedSignalCause) Is(target error) bool { return target == context.Canceled }

// firstReceivedSignal is the signal that started the soft shutdown. kit does
// not say which one did; with only one kind received it is that one.
func firstReceivedSignal(subscription graceful.Subscriptionx) os.Signal {
	select {
	case <-subscription.Interrupt():
		return os.Interrupt
	default:
		return syscall.SIGTERM
	}
}
