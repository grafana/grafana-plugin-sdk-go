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

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

// InstanceFactory constructs dependencies for one revision of a parent resource.
// The parent is a private copy. The context is canceled when all callers waiting
// for construction leave, or the manager closes. A single caller's deadline does
// not cancel construction while other callers are waiting. The context is also
// canceled when construction returns; use Close for longer-lived work.
// Do not retain the context or cache caller-specific credentials: handlers receive
// each caller's context separately. On error, return Close for partial resources
// needing cleanup, or release them before returning empty ResourceHandlers.
type InstanceFactory func(context.Context, *pluginproto.ResourceObject) (ResourceHandlers, error)

// InstanceOption configures a managed-instance cache.
type InstanceOption func(*instanceOptions) error

type instanceOptions struct {
	capacity int
	ttl      time.Duration
}

// WithInstanceCapacity sets the maximum number of cached instances. Zero uses
// the default of 128. Construction and evicted instances still serving requests
// can temporarily exceed this limit. Negative values are invalid.
func WithInstanceCapacity(capacity int) InstanceOption {
	return func(opts *instanceOptions) error {
		if capacity < 0 {
			return errors.New("instance capacity must not be negative")
		}
		opts.capacity = capacity
		if opts.capacity == 0 {
			opts.capacity = 128
		}
		return nil
	}
}

// WithInstanceTTL expires instances after ttl, measured from successful
// construction. Access does not extend the TTL. Zero disables expiration (the
// default); negative values are invalid. Expiration removes an instance from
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

// InstanceManager supplies handlers that share an LRU cache. Keys contain the
// parent's namespace, group, API version, resource, name and resource version.
// A new revision creates a separate instance; revisions are not ordered.
// Assign Close to Config.Close when using Run. Do not copy a manager.
type InstanceManager struct {
	direct   Handlers
	factory  InstanceFactory
	capacity int
	ttl      time.Duration
	mu       sync.Mutex
	entries  map[instanceKey]*instanceEntry
	lru      list.List
	closed   bool
	done     chan struct{}
	live     sync.WaitGroup
	closeErr error
}

type instanceKey struct {
	namespace, group, version, resource, name, rv string
}

type instanceEntry struct {
	key                                 instanceKey
	ready                               chan struct{}
	cancel                              context.CancelFunc
	instance                            ResourceHandlers
	err                                 error
	refs                                int // Waiting callers and requests holding a lease.
	built, abandoned, retired, disposed bool
	element                             *list.Element
	expiresAt                           time.Time
	timer                               *time.Timer
}

// NewInstanceManager constructs an empty cache. Factories run lazily, once per
// concurrent miss for a key. Failed constructions are not cached.
// Defaults are 128 cached instances and no expiration. Options apply in order;
// the last value for each setting wins.
func NewInstanceManager(direct Handlers, factory InstanceFactory, options ...InstanceOption) (*InstanceManager, error) {
	if factory == nil {
		return nil, errors.New("instance factory is required")
	}
	opts := instanceOptions{capacity: 128}
	for _, option := range options {
		if option == nil {
			return nil, errors.New("instance option must not be nil")
		}
		if err := option(&opts); err != nil {
			return nil, err
		}
	}
	return &InstanceManager{
		direct: direct, factory: factory, capacity: opts.capacity, ttl: opts.ttl,
		entries: make(map[instanceKey]*instanceEntry), done: make(chan struct{}),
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

func (m *InstanceManager) acquire(ctx context.Context, parent *pluginproto.ResourceObject) (*instanceEntry, error) {
	key, err := parentKey(parent)
	if err != nil {
		return nil, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, status.FromContextError(err).Err()
		}
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return nil, instanceManagerClosed()
		}
		entry := m.entries[key]
		// Enforce the deadline even when the expiration callback is delayed.
		if entry != nil && !entry.expiresAt.IsZero() && !time.Now().Before(entry.expiresAt) {
			m.retireLocked(entry)
			entry = nil
		}
		if entry != nil && entry.abandoned {
			// The last waiter canceled this factory. Let it exit before retrying the key.
			m.mu.Unlock()
			select {
			case <-entry.ready:
				continue
			case <-ctx.Done():
				return nil, status.FromContextError(ctx.Err()).Err()
			case <-m.done:
				return nil, instanceManagerClosed()
			}
		}
		if entry == nil {
			factoryCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
			entry = &instanceEntry{key: key, ready: make(chan struct{}), cancel: cancel}
			m.entries[key] = entry
			m.live.Add(1)
			parentCopy := proto.Clone(parent).(*pluginproto.ResourceObject)
			go m.construct(factoryCtx, parentCopy, entry)
		}
		entry.refs++
		if entry.element != nil {
			m.lru.MoveToFront(entry.element)
		}
		m.mu.Unlock()
		return m.await(ctx, entry)
	}
}

func (m *InstanceManager) await(ctx context.Context, entry *instanceEntry) (*instanceEntry, error) {
	select {
	case <-entry.ready:
		m.mu.Lock()
		err := entry.err
		if m.closed {
			err = instanceManagerClosed()
		}
		m.mu.Unlock()
		if ctx.Err() != nil {
			err = status.FromContextError(ctx.Err()).Err()
		}
		if err != nil {
			m.release(entry)
			return nil, err
		}
		return entry, nil
	case <-ctx.Done():
		m.release(entry)
		return nil, status.FromContextError(ctx.Err()).Err()
	case <-m.done:
		m.release(entry)
		return nil, instanceManagerClosed()
	}
}

func (m *InstanceManager) construct(ctx context.Context, parent *pluginproto.ResourceObject, entry *instanceEntry) {
	instance, err := invokeInstanceFactory(m.factory, ctx, parent)
	m.mu.Lock()
	defer m.mu.Unlock()
	entry.cancel()
	entry.cancel = nil
	entry.instance, entry.err, entry.built = instance, err, true
	if err != nil || entry.abandoned || m.closed {
		m.retireLocked(entry)
	} else {
		if m.ttl > 0 {
			entry.expiresAt = time.Now().Add(m.ttl)
			entry.timer = time.AfterFunc(m.ttl, func() {
				m.mu.Lock()
				defer m.mu.Unlock()
				m.retireLocked(entry)
			})
		}
		entry.element = m.lru.PushFront(entry)
		for m.lru.Len() > m.capacity {
			m.retireLocked(m.lru.Back().Value.(*instanceEntry))
		}
	}
	close(entry.ready)
}

func invokeInstanceFactory(factory InstanceFactory, ctx context.Context, parent *pluginproto.ResourceObject) (instance ResourceHandlers, err error) {
	// Factories run outside the gRPC goroutine, so its recovery interceptor cannot catch them.
	defer func() {
		if value := recover(); value != nil {
			logging.DefaultLogger.Error("Instance factory panicked", "panic", value)
			err = status.Error(codes.Internal, "instance factory panicked")
		}
	}()
	return factory(ctx, parent)
}

func (m *InstanceManager) release(entry *instanceEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry.refs--
	if entry.refs == 0 && !entry.built {
		entry.abandoned = true
		entry.cancel()
	}
	m.disposeLocked(entry)
}

func (m *InstanceManager) retireLocked(entry *instanceEntry) {
	if entry.timer != nil {
		entry.timer.Stop()
		entry.timer = nil
	}
	entry.retired = true
	if m.entries[entry.key] == entry {
		delete(m.entries, entry.key)
	}
	if entry.element != nil {
		m.lru.Remove(entry.element)
		entry.element = nil
	}
	m.disposeLocked(entry)
}

func (m *InstanceManager) disposeLocked(entry *instanceEntry) {
	if !entry.retired || !entry.built || entry.refs != 0 || entry.disposed {
		return
	}
	entry.disposed = true
	go m.dispose(entry)
}

func (m *InstanceManager) dispose(entry *instanceEntry) {
	defer m.live.Done()
	err := closeInstance(entry.instance)
	if err != nil {
		logging.DefaultLogger.Error("Closing managed instance", "group", entry.key.group, "resource", entry.key.resource, "name", entry.key.name, "namespace", entry.key.namespace, "error", err)
		m.mu.Lock()
		if m.closed {
			m.closeErr = errors.Join(m.closeErr, err)
		}
		m.mu.Unlock()
	}
}

func closeInstance(instance ResourceHandlers) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("instance cleanup panicked: %v", value)
		}
	}()
	if instance.Close != nil {
		return instance.Close()
	}
	return nil
}

func instanceManagerClosed() error {
	return status.Error(codes.Unavailable, "instance manager is closed")
}

// Close rejects new requests, cancels construction, and waits for active requests
// and cleanup. It is safe to call concurrently or more than once. Factories must
// honor cancellation; handlers and cleanup must return for Close to finish.
// Do not call Close from the manager's factory, handlers or cleanup callbacks.
// Eviction errors are logged; errors from cleanup during shutdown are also returned.
func (m *InstanceManager) Close() error {
	m.mu.Lock()
	if !m.closed {
		m.closed = true
		close(m.done)
		for _, entry := range m.entries {
			if entry.cancel != nil {
				entry.cancel()
			}
			m.retireLocked(entry)
		}
	}
	m.mu.Unlock()
	m.live.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closeErr
}
