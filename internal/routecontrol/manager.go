package routecontrol

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"time"
)

type Receipt struct {
	Tag  string `json:"tag"`
	Hash string `json:"hash"`
}
type State struct {
	Fallbacks map[string]Receipt `json:"fallbacks,omitempty"`
	Router    *pb.Typed          `json:"router,omitempty"`
	Tags      []string           `json:"tags"`
	Hash      string             `json:"hash"`
	Probe     *Receipt           `json:"probe,omitempty"`
}
type Manager struct {
	mu               sync.Mutex
	Compiler         Compiler
	Client           *xray.Client
	Recovery         *xray.Client
	Path             string
	state            State
	plan             *Plan
	key              string
	failedKey        string
	failedAt         time.Time
	SpeedDownloadURL string
	SpeedUploadURL   string
	Target           string
}

func New(compiler Compiler, client, recovery *xray.Client, path string) (*Manager, error) {
	m := &Manager{Compiler: compiler, Client: client, Recovery: recovery, Path: path, SpeedDownloadURL: "https://speed.cloudflare.com/__down?bytes=67108864", SpeedUploadURL: "https://speed.cloudflare.com/__up", Target: "https://www.gstatic.com/generate_204"}
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &m.state) != nil {
			return nil, errors.New("invalid_routing_journal")
		}
	} else if !os.IsNotExist(err) {
		return nil, errors.New("routing_journal_unavailable")
	}
	if m.state.Fallbacks == nil {
		m.state.Fallbacks = map[string]Receipt{}
	}
	for tag, r := range m.state.Fallbacks {
		if !validFallbackReceipt(tag, r) {
			return nil, errors.New("invalid_routing_journal")
		}
	}
	return m, nil
}
func (m *Manager) save() error {
	if err := os.MkdirAll(filepath.Dir(m.Path), 0700); err != nil {
		return errors.New("routing_journal_failed")
	}
	data, _ := json.Marshal(m.state)
	f, err := os.CreateTemp(filepath.Dir(m.Path), ".routing-*")
	if err != nil {
		return errors.New("routing_journal_failed")
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.New("routing_journal_failed")
	}
	if os.Rename(name, m.Path) != nil {
		return errors.New("routing_journal_failed")
	}
	dir, err := os.Open(filepath.Dir(m.Path))
	if err != nil {
		return errors.New("routing_journal_failed")
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return errors.New("routing_journal_failed")
	}
	return nil
}
func (m *Manager) Ensure(ctx context.Context, source remnawave.RouteSource, owned json.RawMessage) (remnawave.Snapshot, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snapshot := source.Snapshot
	key := digest(append(append([]byte{}, owned...), source.Routing...))
	if m.failedKey == key && time.Since(m.failedAt) < 30*time.Second {
		return snapshot, "", errors.New("routing_apply_backoff")
	}
	if m.plan == nil || m.key != key {
		if m.failedKey == key && time.Since(m.failedAt) < 30*time.Second {
			return snapshot, "", errors.New("routing_compile_backoff")
		}
		plan, err := m.Compiler.Build(ctx, source, owned)
		if err != nil {
			m.failedKey = key
			m.failedAt = time.Now()
			return snapshot, "", err
		}
		m.plan = &plan
		m.key = key
		m.failedKey = ""
	}
	plan := m.plan
	// Keep a second already-established control connection alive across router
	// replacement; it can restore the last good router if the primary RPC fails.
	if _, err := m.Recovery.Uptime(ctx); err != nil {
		return snapshot, "", errors.New("routing_recovery_channel_unavailable")
	}
	if m.state.Router == nil {
		baseline, err := m.Compiler.Baseline(ctx, source)
		if err != nil {
			return snapshot, "", err
		}
		m.state.Router = baseline
		tags, err := m.Client.Rules(ctx)
		if err != nil {
			return snapshot, "", err
		}
		m.state.Tags = tags
		if err = m.save(); err != nil {
			return snapshot, "", err
		}
	}
	blocks, err := m.Client.List(ctx)
	if err != nil {
		return snapshot, "", err
	}
	if h, exists := blocks[BlockTag]; exists {
		if h != xray.Hash(plan.Block) {
			return snapshot, "", errors.New("probe_block_conflict")
		}
	} else {
		if err = m.Client.AddRaw(ctx, plan.Block); err != nil {
			return snapshot, "", errors.New("probe_block_failed")
		}
	}
	if err = m.ensureFallbacks(ctx, blocks); err != nil {
		return snapshot, "", err
	}
	inbound, err := m.Client.Inbounds(ctx)
	if err != nil {
		return snapshot, "", err
	}
	if h, exists := inbound[InboundTag]; exists && h != xray.InboundHash(plan.Inbound) {
		return snapshot, "", errors.New("probe_inbound_conflict")
	}
	actual, err := m.Client.Rules(ctx)
	if err != nil {
		return snapshot, "", err
	}
	if !reflect.DeepEqual(actual, plan.Tags) || m.state.Hash != plan.Hash {
		overrides := map[string]string{}
		for _, b := range source.Snapshot.Balancers {
			_, target, err := m.Client.Balancer(ctx, b.Tag)
			if err == nil && target != "" {
				overrides[b.Tag] = target
			}
		}
		rollback := func() error {
			m.failedKey = key
			m.failedAt = time.Now()
			call, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if err := m.Recovery.ReplaceRouting(call, m.state.Router); err != nil {
				return errors.New("routing_recovery_failed")
			}
			for tag, target := range overrides {
				_ = m.Recovery.SetOverride(call, tag, target)
			}
			return errors.New("routing_apply_failed_restored")
		}
		if err = m.Client.ReplaceRouting(ctx, plan.Router); err != nil {
			return snapshot, "", rollback()
		}
		actual, err = m.Client.Rules(ctx)
		if err != nil || !reflect.DeepEqual(actual, plan.Tags) {
			return snapshot, "", rollback()
		}
		for _, b := range plan.Balancers {
			if target := overrides[b.Tag]; target != "" {
				if err = m.Client.SetOverride(ctx, b.Tag, target); err != nil {
					return snapshot, "", rollback()
				}
			}
		}
	}
	if m.state.Hash != plan.Hash {
		m.state.Router = plan.Router
		m.state.Tags = plan.Tags
		m.state.Hash = plan.Hash
		if err = m.save(); err != nil {
			return snapshot, "", err
		}
	}
	if _, exists := inbound[InboundTag]; !exists {
		if err = m.Client.AddInbound(ctx, plan.Inbound); err != nil {
			return snapshot, "", errors.New("probe_inbound_failed")
		}
	}
	inbound, err = m.Client.Inbounds(ctx)
	if err != nil || inbound[InboundTag] != xray.InboundHash(plan.Inbound) {
		return snapshot, "", errors.New("probe_inbound_failed")
	}
	if err = m.cleanupFallbacks(ctx); err != nil {
		return snapshot, "", err
	}
	if err = m.cleanup(ctx); err != nil {
		return snapshot, "", err
	}
	snapshot.Balancers = []remnawave.Balancer{}
	for _, b := range plan.Balancers {
		if b.Tag != BalancerTag {
			snapshot.Balancers = append(snapshot.Balancers, b)
		}
	}
	return snapshot, plan.Hash, nil
}
func (m *Manager) cleanup(ctx context.Context) error {
	if m.state.Probe == nil {
		return nil
	}
	receipt := m.state.Probe
	items, err := m.Client.List(ctx)
	if err != nil {
		return err
	}
	if hash, exists := items[receipt.Tag]; exists {
		if hash != receipt.Hash {
			return errors.New("probe_ownership_conflict")
		}
		if err = m.Client.Remove(ctx, receipt.Tag); err != nil {
			return errors.New("probe_cleanup_failed")
		}
		items, err = m.Client.List(ctx)
		if err != nil {
			return errors.New("probe_cleanup_failed")
		}
		if _, exists = items[receipt.Tag]; exists {
			return errors.New("probe_cleanup_failed")
		}
	}
	m.state.Probe = nil
	return m.save()
}
