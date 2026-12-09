package operator

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/util/wait"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

const (
	defaultPeriodicInterval      = 5 * time.Minute
	DefaultPeriodicRetryInterval = 5 * time.Second
	informerRetryJitter          = 0.1
)

// PeriodicListOptions sets defaults for scheduled LIST delivery. A kind's
// resync settings and the app's informer settings take precedence.
type PeriodicListOptions struct {
	ResyncInterval time.Duration
	PageSize       int64
	RetryInterval  time.Duration
}

// NewPeriodicList offers scheduled delivery of full objects from a paginated LIST.
// When built for plain handlers through BuildInformer, it applies
// WatchResyncOptions.Ignore to the current object. Objects being deleted still
// reach the handler.
func NewPeriodicList(defaults PeriodicListOptions) InformerMechanism {
	return newPeriodicList(defaults, func(lister *clientLister) periodicListDelivery {
		return completeListDelivery(lister)
	})
}

// NewStreamingPeriodicList offers scheduled full-object delivery one page at a
// time. It dispatches each page through Add before requesting the next and
// reports synced once the first complete sweep has been dispatched. A failure
// on a later page leaves earlier deliveries in place. A retry starts at the
// first page, so handlers may receive the same objects again.
// It applies WatchResyncOptions.Ignore the same way as NewPeriodicList.
func NewStreamingPeriodicList(defaults PeriodicListOptions) InformerMechanism {
	return newPeriodicList(defaults, func(lister *clientLister) periodicListDelivery {
		return lister.stream
	})
}

func newPeriodicList(defaults PeriodicListOptions, deliveryFor func(*clientLister) periodicListDelivery) InformerMechanism {
	return NewInformerMechanism(periodicWatchOptions(WatchDetailFullObject), func(
		kind resource.Kind, clients resource.ClientGenerator, opts InformerOptions,
	) (Informer, error) {
		lister, err := clientListerFor(kind, clients, listOptionsFor(opts, defaults.PageSize))
		if err != nil {
			return nil, err
		}
		informer, err := newPeriodicInformer(kind, deliveryFor(lister), periodicOptions(opts, defaults), WatchDetailFullObject)
		if err != nil {
			return nil, err
		}
		if resync := opts.WatchNeeds.Resync; resync != nil && opts.handlerMode == plainInformerHandler && !opts.DisableResyncIgnore {
			informer.ignore = resync.Ignore
		}
		return informer, nil
	})
}

func periodicWatchOptions(detail WatchDetail) WatchOptions {
	return WatchOptions{Resync: &WatchResyncOptions{Detail: detail, Distribution: WatchDistributionAll}}
}

func periodicOptions(opts InformerOptions, defaults PeriodicListOptions) PeriodicInformerOptions {
	return PeriodicInformerOptions{ResyncInterval: resyncIntervalOr(opts, defaults.ResyncInterval), RetryInterval: defaults.RetryInterval,
		EventTimeout: opts.EventTimeout, ErrorHandler: opts.ErrorHandler}
}

func resyncIntervalOr(opts InformerOptions, fallback time.Duration) time.Duration {
	if resync := opts.ResyncOptions(); resync != nil && resync.Interval > 0 {
		return resync.Interval
	}
	return fallback
}

// PeriodicInformerOptions configures a scheduled LIST. EventTimeout bounds each
// handler's context. A handler must honor cancellation to stop early.
type PeriodicInformerOptions struct {
	ResyncInterval time.Duration
	RetryInterval  time.Duration
	EventTimeout   time.Duration
	ErrorHandler   func(context.Context, error)
}

type periodicListDelivery func(context.Context, func([]resource.Object) error) error

// PeriodicInformer runs one LIST sweep at a time and dispatches objects
// through Add. Objects removed between sweeps generate no delete event.
type PeriodicInformer struct {
	kind   resource.Kind
	list   periodicListDelivery
	opts   PeriodicInformerOptions
	detail WatchDetail
	ignore WatchIgnoreFunc

	mu       sync.Mutex
	handlers []ResourceWatcher
	started  bool
	synced   chan struct{}
	stopped  chan struct{}
}

// NewPeriodicInformer creates an informer whose lister returns full objects.
func NewPeriodicInformer(kind resource.Kind, lister ResourceLister, opts PeriodicInformerOptions) (*PeriodicInformer, error) {
	return newPeriodicInformer(kind, completeListDelivery(lister), opts, WatchDetailFullObject)
}

// NewIdentityPeriodicInformer delivers identities from a complete scheduled LIST.
func NewIdentityPeriodicInformer(kind resource.Kind, lister ResourceLister, opts PeriodicInformerOptions) (*PeriodicInformer, error) {
	return newPeriodicInformer(kind, completeListDelivery(lister), opts, WatchDetailIdentity)
}

func newPeriodicInformer(kind resource.Kind, list periodicListDelivery, opts PeriodicInformerOptions, detail WatchDetail) (*PeriodicInformer, error) {
	if kind.Schema == nil || list == nil {
		return nil, errors.New("periodic informer requires a kind and lister")
	}
	if opts.ResyncInterval <= 0 {
		opts.ResyncInterval = defaultPeriodicInterval
	}
	if opts.RetryInterval <= 0 {
		opts.RetryInterval = DefaultPeriodicRetryInterval
	}
	if opts.ErrorHandler == nil {
		opts.ErrorHandler = DefaultErrorHandler
	}
	return &PeriodicInformer{kind: kind, list: list, opts: opts, detail: detail,
		synced: make(chan struct{}), stopped: make(chan struct{})}, nil
}

func completeListDelivery(lister ResourceLister) periodicListDelivery {
	if lister == nil {
		return nil
	}
	return func(ctx context.Context, deliver func([]resource.Object) error) error {
		objects, _, err := lister.List(ctx)
		if err != nil {
			return err
		}
		return deliver(objects)
	}
}

func (p *PeriodicInformer) WatchOptions() WatchOptions { return periodicWatchOptions(p.detail) }
func (p *PeriodicInformer) Schema() resource.Schema    { return p.kind.Schema }

func (p *PeriodicInformer) AddEventHandler(handler ResourceWatcher) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started || handler == nil {
		return errors.New("register a non-nil periodic informer handler before Run")
	}
	p.handlers = append(p.handlers, handler)
	return nil
}

func (p *PeriodicInformer) WaitForSync(ctx context.Context) error {
	if p.HasSynced() {
		return nil
	}
	select {
	case <-p.synced:
		return nil
	case <-p.stopped:
		return errors.New("periodic informer stopped before syncing")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *PeriodicInformer) HasSynced() bool {
	select {
	case <-p.synced:
		return true
	default:
		return false
	}
}

func (p *PeriodicInformer) HealthCheckName() string {
	return "periodic-informer-" + p.kind.GroupVersionKind().String()
}

func (p *PeriodicInformer) HealthCheck(context.Context) error {
	select {
	case <-p.stopped:
		return errors.New("periodic informer has stopped")
	default:
		if !p.HasSynced() {
			return errors.New("periodic informer has not synced")
		}
		return nil
	}
}

func (p *PeriodicInformer) Run(ctx context.Context) error {
	p.mu.Lock()
	if p.started {
		p.mu.Unlock()
		return errors.New("periodic informer can only run once")
	}
	p.started = true
	p.mu.Unlock()
	defer close(p.stopped)

	for ctx.Err() == nil {
		delay := p.opts.ResyncInterval
		if err := p.sweep(ctx); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			p.opts.ErrorHandler(ctx, err)
			delay = p.opts.RetryInterval
		} else if !p.HasSynced() {
			close(p.synced)
		}
		if !waitInformerInterval(ctx, delay) {
			break
		}
	}
	return nil
}

func (p *PeriodicInformer) sweep(ctx context.Context) error {
	deliveryCtx := ContextWithDelivery(ctx, DeliveryRelist)
	if !p.HasSynced() {
		deliveryCtx = contextWithInitialList(deliveryCtx)
	}
	err := p.list(ctx, func(objects []resource.Object) error {
		return p.dispatch(deliveryCtx, objects)
	})
	if err != nil {
		return fmt.Errorf("periodic LIST: %w", err)
	}
	return nil
}

func (p *PeriodicInformer) dispatch(ctx context.Context, objects []resource.Object) error {
	for _, obj := range objects {
		if err := ctx.Err(); err != nil {
			return err
		}
		value := reflect.ValueOf(obj)
		if obj == nil || (value.Kind() == reflect.Pointer && value.IsNil()) {
			p.opts.ErrorHandler(ctx, ErrNilObject)
			continue
		}
		if p.ignore.Ignores(obj) {
			continue
		}
		for _, handler := range p.handlers {
			if err := ctx.Err(); err != nil {
				return err
			}
			delivered := obj
			if len(p.handlers) > 1 {
				delivered = obj.Copy()
			}
			err := withInformerEventTimeout(ctx, p.opts.EventTimeout, handler, func(eventCtx context.Context) error {
				return handler.Add(eventCtx, delivered)
			})
			if err != nil {
				p.opts.ErrorHandler(ctx, err)
			}
		}
	}
	return ctx.Err()
}

func waitInformerInterval(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(wait.Jitter(delay, informerRetryJitter))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
