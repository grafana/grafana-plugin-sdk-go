package plugin

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"k8s.io/apimachinery/pkg/runtime/schema"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

// InstanceFactoryFunc constructs dependencies for one revision of a parent resource.
// The parent is a private copy. The context is canceled when all callers waiting
// for construction leave, or the manager closes. A single caller's deadline does
// not cancel construction while other callers are waiting. The context is also
// canceled when construction returns; use Close for longer-lived work.
// Do not retain the context or cache caller-specific credentials: handlers receive
// each caller's context separately. On error, return Close for partial resources
// needing cleanup, or release them before returning empty Instance.
type InstanceFactoryFunc func(context.Context, *pluginproto.ResourceObject) (Instance, error)

// InstanceOption configures an instance.
type InstanceOption func(*instanceOptions) error

type instanceOptions struct {
	capacity    int
	ttl         time.Duration
	idleTimeout time.Duration
}

// WithInstanceCacheCapacity sets the maximum number of cached entries. Zero uses
// the default of 128. Construction and evicted entries still serving requests
// can temporarily exceed this limit. Negative values are invalid.
func WithInstanceCacheCapacity(capacity int) InstanceOption {
	return func(opts *instanceOptions) error {
		if capacity < 0 {
			return errors.New("instance capacity must not be negative")
		}
		opts.capacity = capacity
		return nil
	}
}

// WithInstanceTTL expires entries after ttl, measured from successful
// construction. Access does not extend the TTL. Zero disables expiration (the
// default); negative values are invalid. Expiration removes an entry from
// the cache automatically, but cleanup waits for active requests to finish.
func WithInstanceTTL(ttl time.Duration) InstanceOption {
	return func(opts *instanceOptions) error {
		if ttl < 0 {
			return errors.New("instance TTL must not be negative")
		}
		opts.ttl = ttl
		return nil
	}
}

// WithInstanceIdleTimeout closes entries after they have no active requests
// for timeout. A new request resets the idle period. Zero disables idle expiration
// (the default); negative values are invalid. TTL remains an independent limit.
func WithInstanceIdleTimeout(timeout time.Duration) InstanceOption {
	return func(opts *instanceOptions) error {
		if timeout < 0 {
			return errors.New("instance idle timeout must not be negative")
		}
		opts.idleTimeout = timeout
		return nil
	}
}

// instanceManager caches handlers and shared dependencies by parent resource revision.
// Its LRU cache keys contain the
// parent's namespace, group, API version, resource, name and resource version.
// A different revision or API version retires the previous entry for that resource.
// Existing requests finish before cleanup. Revisions follow arrival order.
// ManageInstances wires cleanup into RunOpts.Close. Do not copy a manager.
type instanceManager struct {
	direct      Handlers
	resource    schema.GroupResource
	factory     InstanceFactoryFunc
	capacity    int
	ttl         time.Duration
	idleTimeout time.Duration
	mu          sync.Mutex
	entries     map[instanceKey]*instanceEntry // Entries available for acquisition.
	current     map[resourceIdentity]*instanceEntry
	all         map[*instanceEntry]struct{} // Includes retired construction and cleanup.
	metrics     instanceMetrics
	lru         list.List
	closed      bool
	done        chan struct{}
	live        sync.WaitGroup
	closeErr    error
}

type instanceKey struct {
	namespace, group, version, resource, name, rv string
}

// resourceIdentity deliberately excludes API version and revision: either change
// replaces the current entry for the same parent resource.
type resourceIdentity struct {
	namespace, group, resource, name string
}

func (k instanceKey) identity() resourceIdentity {
	return resourceIdentity{k.namespace, k.group, k.resource, k.name}
}

type instanceEntry struct {
	key                                 instanceKey
	ready                               chan struct{}
	cancel                              context.CancelFunc
	handlers                            Instance
	err                                 error
	refs                                int // Waiting callers and requests holding a lease.
	built, abandoned, retired, disposed bool
	element                             *list.Element
	expiresAt                           time.Time
	timer                               *time.Timer
	idleTimer                           *time.Timer
	idleDeadline                        time.Time
	draining                            bool
}

// newInstanceManager constructs an empty cache. Factories run lazily, once per
// concurrent miss for a key. Failed constructions are not cached.
// Defaults are 128 cached entries and no expiration. Options apply in order;
// the last value for each setting wins.
func newInstanceManager(pluginID string, direct Handlers, resource schema.GroupResource, factory InstanceFactoryFunc, options ...InstanceOption) (*instanceManager, error) {
	if resource.Group == "" || resource.Resource == "" {
		return nil, errors.New("instance requires group and resource")
	}
	if factory == nil {
		return nil, errors.New("instance factory is required")
	}
	opts := instanceOptions{}
	for _, option := range options {
		if option == nil {
			return nil, errors.New("instance option must not be nil")
		}
		if err := option(&opts); err != nil {
			return nil, err
		}
	}
	for _, scope := range pluginconfig.InstanceSections(pluginID, resource.String()) {
		settings, err := pluginconfig.Instances(scope)
		if err != nil {
			return nil, err
		}
		if settings.Capacity != nil {
			opts.capacity = *settings.Capacity
		}
		if settings.TTL != nil {
			opts.ttl = *settings.TTL
		}
		if settings.IdleTimeout != nil {
			opts.idleTimeout = *settings.IdleTimeout
		}
	}
	if opts.capacity == 0 {
		opts.capacity = 128
	}
	return &instanceManager{
		direct:      direct,
		resource:    resource,
		factory:     factory,
		capacity:    opts.capacity,
		ttl:         opts.ttl,
		idleTimeout: opts.idleTimeout,
		metrics:     newInstanceMetrics(),
		entries:     make(map[instanceKey]*instanceEntry),
		current:     make(map[resourceIdentity]*instanceEntry),
		all:         make(map[*instanceEntry]struct{}),
		done:        make(chan struct{}),
	}, nil
}

func parentKey(parent *pluginproto.ResourceObject) (instanceKey, error) {
	if parent == nil {
		return instanceKey{}, status.Error(codes.InvalidArgument, "managed handler requires a parent resource")
	}
	if parent.GetGroup() == "" || parent.GetVersion() == "" || parent.GetResource() == "" || parent.GetName() == "" || parent.GetRv() == "" {
		return instanceKey{}, status.Error(codes.InvalidArgument, "managed parent requires group, version, resource, name and resource version")
	}
	return instanceKey{parent.GetNamespace(), parent.GetGroup(), parent.GetVersion(), parent.GetResource(), parent.GetName(), parent.GetRv()}, nil
}

func (r *instanceManager) acquire(ctx context.Context, parent *pluginproto.ResourceObject) (*instanceEntry, error) {
	key, err := parentKey(parent)
	if err != nil {
		return nil, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, status.FromContextError(err).Err()
		}
		r.mu.Lock()
		if r.closed {
			r.mu.Unlock()
			return nil, instanceManagerClosed()
		}
		if previous := r.current[key.identity()]; previous != nil && previous.key != key {
			r.retireLocked(previous, "revision")
		}
		entry := r.entries[key]
		// Enforce the deadline even when the expiration callback is delayed.
		if entry != nil && !entry.expiresAt.IsZero() && !time.Now().Before(entry.expiresAt) {
			r.retireLocked(entry, "ttl")
			entry = nil
		}
		if entry != nil && !entry.idleDeadline.IsZero() && !time.Now().Before(entry.idleDeadline) {
			r.retireLocked(entry, "idle")
			entry = nil
		}
		if entry != nil && entry.abandoned {
			// The last waiter canceled this factory. Let it exit before retrying the key.
			r.mu.Unlock()
			select {
			case <-entry.ready:
				continue
			case <-ctx.Done():
				return nil, status.FromContextError(ctx.Err()).Err()
			case <-r.done:
				return nil, instanceManagerClosed()
			}
		}
		if entry == nil {
			factoryCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
			entry = &instanceEntry{key: key, ready: make(chan struct{}), cancel: cancel}
			r.entries[key] = entry
			r.current[key.identity()] = entry
			r.all[entry] = struct{}{}
			r.metrics.cached.WithLabelValues(key.group, key.resource).Inc()
			// Expose zero values for resource types that have not drained or failed yet.
			r.metrics.draining.WithLabelValues(key.group, key.resource)
			r.metrics.failures.WithLabelValues(key.group, key.resource)
			r.live.Add(1)
			parentCopy := proto.Clone(parent).(*pluginproto.ResourceObject)
			go r.construct(factoryCtx, parentCopy, entry)
		}
		r.stopIdleLocked(entry)
		entry.refs++
		if entry.element != nil {
			r.lru.MoveToFront(entry.element)
		}
		r.mu.Unlock()
		return r.await(ctx, entry)
	}
}

func (r *instanceManager) await(ctx context.Context, entry *instanceEntry) (*instanceEntry, error) {
	select {
	case <-entry.ready:
		r.mu.Lock()
		err := entry.err
		if r.closed {
			err = instanceManagerClosed()
		}
		r.mu.Unlock()
		if ctx.Err() != nil {
			err = status.FromContextError(ctx.Err()).Err()
		}
		if err != nil {
			r.release(entry)
			return nil, err
		}
		return entry, nil
	case <-ctx.Done():
		r.release(entry)
		return nil, status.FromContextError(ctx.Err()).Err()
	case <-r.done:
		r.release(entry)
		return nil, instanceManagerClosed()
	}
}

func (r *instanceManager) construct(ctx context.Context, parent *pluginproto.ResourceObject, entry *instanceEntry) {
	handlers, err := invokeInstanceFactory(r.factory, ctx, parent)
	r.mu.Lock()
	defer r.mu.Unlock()
	entry.cancel()
	entry.cancel = nil
	entry.handlers, entry.err, entry.built = handlers, err, true
	if err != nil {
		r.metrics.failures.WithLabelValues(entry.key.group, entry.key.resource).Inc()
	}
	if err != nil || entry.abandoned || r.closed || entry.retired {
		reason := "construction_failed"
		if entry.abandoned {
			reason = "canceled"
		}
		if r.closed {
			reason = "shutdown"
		}
		r.retireLocked(entry, reason)
	} else {
		if r.ttl > 0 {
			entry.expiresAt = time.Now().Add(r.ttl)
			entry.timer = time.AfterFunc(r.ttl, func() {
				r.mu.Lock()
				defer r.mu.Unlock()
				r.retireLocked(entry, "ttl")
			})
		}
		entry.element = r.lru.PushFront(entry)
		for r.lru.Len() > r.capacity {
			r.retireLocked(r.lru.Back().Value.(*instanceEntry), "capacity")
		}
	}
	close(entry.ready)
}

func invokeInstanceFactory(factory InstanceFactoryFunc, ctx context.Context, parent *pluginproto.ResourceObject) (handlers Instance, err error) {
	// Factories run outside the gRPC goroutine, so its recovery interceptor cannot catch them.
	defer func() {
		if value := recover(); value != nil {
			logging.DefaultLogger.Error("Instance factory panicked", "panic", value)
			err = status.Error(codes.Internal, "instance factory panicked")
		}
	}()
	return factory(ctx, parent)
}

func (r *instanceManager) release(entry *instanceEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry.refs--
	if entry.refs == 0 && !entry.built {
		entry.abandoned = true
		entry.cancel()
	}
	if entry.refs == 0 && entry.built && !entry.retired && r.idleTimeout > 0 {
		entry.idleDeadline = time.Now().Add(r.idleTimeout)
		if entry.idleTimer == nil {
			entry.idleTimer = time.AfterFunc(r.idleTimeout, func() { r.expireIdle(entry) })
		} else {
			entry.idleTimer.Reset(r.idleTimeout)
		}
	}
	r.disposeLocked(entry)
}

// expireIdle may run after Stop or Reset when an earlier callback was already
// waiting for the lock. Only the current idle deadline can retire the entry.
func (r *instanceManager) expireIdle(entry *instanceEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !entry.retired && entry.refs == 0 && !entry.idleDeadline.IsZero() && !time.Now().Before(entry.idleDeadline) {
		r.retireLocked(entry, "idle")
	}
}

func (r *instanceManager) stopIdleLocked(entry *instanceEntry) {
	if entry.idleTimer != nil {
		entry.idleTimer.Stop()
	}
	entry.idleDeadline = time.Time{}
}

func (r *instanceManager) retireLocked(entry *instanceEntry, reason string) {
	if entry.retired {
		r.disposeLocked(entry)
		return
	}
	r.stopIdleLocked(entry)
	r.metrics.evictions.WithLabelValues(entry.key.group, entry.key.resource, reason).Inc()
	if entry.refs > 0 {
		entry.draining = true
		r.metrics.draining.WithLabelValues(entry.key.group, entry.key.resource).Inc()
	}
	if entry.timer != nil {
		entry.timer.Stop()
		entry.timer = nil
	}
	entry.retired = true
	if r.entries[entry.key] == entry {
		delete(r.entries, entry.key)
		r.metrics.cached.WithLabelValues(entry.key.group, entry.key.resource).Dec()
	}
	if r.current[entry.key.identity()] == entry {
		delete(r.current, entry.key.identity())
	}
	if entry.element != nil {
		r.lru.Remove(entry.element)
		entry.element = nil
	}
	r.disposeLocked(entry)
}

func (r *instanceManager) disposeLocked(entry *instanceEntry) {
	if entry.draining && entry.refs == 0 {
		entry.draining = false
		r.metrics.draining.WithLabelValues(entry.key.group, entry.key.resource).Dec()
	}
	if !entry.retired || !entry.built || entry.refs != 0 || entry.disposed {
		return
	}
	entry.disposed = true
	go r.dispose(entry)
}

func (r *instanceManager) dispose(entry *instanceEntry) {
	defer r.live.Done()
	defer func() {
		r.mu.Lock()
		delete(r.all, entry)
		r.mu.Unlock()
	}()
	err := closeInstance(entry.handlers)
	if err != nil {
		logging.DefaultLogger.Error("Closing instance", "group", entry.key.group, "resource", entry.key.resource, "name", entry.key.name, "namespace", entry.key.namespace, "error", err)
		r.mu.Lock()
		if r.closed {
			r.closeErr = errors.Join(r.closeErr, err)
		}
		r.mu.Unlock()
	}
}

func closeInstance(handlers Instance) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("instance cleanup panicked: %v", value)
		}
	}()
	if handlers.Close != nil {
		return handlers.Close()
	}
	return nil
}

func instanceManagerClosed() error {
	return status.Error(codes.Unavailable, "instance is closed")
}

// close rejects new requests, cancels construction, and waits for active requests
// and cleanup. It is safe to call concurrently or more than once. Factories must
// honor cancellation; handlers and cleanup must return for Close to finish.
// Do not call close from the instance's factory, handlers or cleanup callbacks.
// Eviction errors are logged; errors from cleanup during shutdown are also returned.
func (r *instanceManager) close() error {
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		close(r.done)
		for entry := range r.all {
			if entry.cancel != nil {
				entry.cancel()
			}
			r.retireLocked(entry, "shutdown")
		}
	}
	r.mu.Unlock()
	r.live.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closeErr
}
