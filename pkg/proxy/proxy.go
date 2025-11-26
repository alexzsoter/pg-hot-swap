package proxy

import (
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

// Proxy is a PostgreSQL wire protocol proxy
type Proxy struct {
	backendAddr atomic.Value
	logger      *zap.Logger
	listener    net.Listener
	
	migrating   atomic.Bool
	queue       chan *queuedConn
	
	activeConns sync.WaitGroup
	shutdown    chan struct{}
}

type queuedConn struct {
	conn net.Conn
	time time.Time
}

// New creates a new proxy instance
func New(backendAddr string, logger *zap.Logger) *Proxy {
	p := &Proxy{
		logger:   logger,
		queue:    make(chan *queuedConn, 10000),
		shutdown: make(chan struct{}),
	}
	p.backendAddr.Store(backendAddr)
	return p
}

// Start begins listening for incoming connections
func (p *Proxy) Start(addr string) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	p.listener = listener
	
	p.logger.Info("Proxy listening", zap.String("addr", addr))
	
	go p.processQueue()
	
	for {
		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-p.shutdown:
				return nil
			default:
				p.logger.Error("Accept failed", zap.Error(err))
				continue
			}
		}
		
		go p.handleConnection(conn)
	}
}

// handleConnection processes a single client connection
func (p *Proxy) handleConnection(clientConn net.Conn) {
	p.activeConns.Add(1)
	defer p.activeConns.Done()
	defer clientConn.Close()
	
	if p.migrating.Load() {
		select {
		case p.queue <- &queuedConn{conn: clientConn, time: time.Now()}:
			p.logger.Debug("Connection queued during migration")
			return
		case <-time.After(5 * time.Second):
			p.logger.Error("Queue full, dropping connection")
			return
		}
	}
	
	p.proxyConnection(clientConn)
}

// proxyConnection creates backend connection and bidirectional copy
func (p *Proxy) proxyConnection(clientConn net.Conn) {
	backendAddr := p.backendAddr.Load().(string)
	
	backendConn, err := net.DialTimeout("tcp", backendAddr, 5*time.Second)
	if err != nil {
		p.logger.Error("Backend connection failed",
			zap.Error(err),
			zap.String("backend", backendAddr),
		)
		return
	}
	defer backendConn.Close()
	
	p.logger.Debug("Connection established",
		zap.String("client", clientConn.RemoteAddr().String()),
		zap.String("backend", backendAddr),
	)
	
	var wg sync.WaitGroup
	wg.Add(2)
	
	go func() {
		defer wg.Done()
		io.Copy(backendConn, clientConn)
	}()
	
	go func() {
		defer wg.Done()
		io.Copy(clientConn, backendConn)
	}()
	
	wg.Wait()
}

// processQueue handles queued connections during migration
func (p *Proxy) processQueue() {
	for {
		select {
		case <-p.shutdown:
			return
		case qc := <-p.queue:
			if !p.migrating.Load() {
				go p.proxyConnection(qc.conn)
				
				queueTime := time.Since(qc.time)
				p.logger.Info("Queued connection processed",
					zap.Duration("queue_time", queueTime),
				)
			} else {
				select {
				case p.queue <- qc:
					// Prevent busy loop while migrating
					time.Sleep(100 * time.Millisecond)
				default:
					p.logger.Error("Queue full on reprocess")
					qc.conn.Close()
				}
			}
		}
	}
}

// Pause enables migration mode (queue new connections)
func (p *Proxy) Pause() {
	p.migrating.Store(true)
	p.logger.Info("Migration mode ENABLED - queuing new connections")
}

// Resume disables migration mode (process queued connections)
func (p *Proxy) Resume() {
	p.migrating.Store(false)
	p.logger.Info("Migration mode DISABLED - processing queue",
		zap.Int("queued", len(p.queue)),
	)
}

// SwitchBackend atomically changes the backend PostgreSQL address
func (p *Proxy) SwitchBackend(newBackendAddr string) {
	oldBackend := p.backendAddr.Load().(string)
	p.backendAddr.Store(newBackendAddr)
	p.logger.Info("Backend switched",
		zap.String("old_backend", oldBackend),
		zap.String("new_backend", newBackendAddr),
	)
}

// GetBackend returns the current backend address
func (p *Proxy) GetBackend() string {
	return p.backendAddr.Load().(string)
}

// IsMigrating returns whether proxy is in migration mode
func (p *Proxy) IsMigrating() bool {
	return p.migrating.Load()
}

// QueuedCount returns number of queued connections
func (p *Proxy) QueuedCount() int {
	return len(p.queue)
}

// Shutdown gracefully stops the proxy
func (p *Proxy) Shutdown() {
	close(p.shutdown)
	if p.listener != nil {
		p.listener.Close()
	}
	
	// Wait for active connections (with timeout)
	done := make(chan struct{})
	go func() {
		p.activeConns.Wait()
		close(done)
	}()
	
	select {
	case <-done:
		p.logger.Info("All connections closed gracefully")
	case <-time.After(10 * time.Second):
		p.logger.Warn("Shutdown timeout, forcing close")
	}
}
