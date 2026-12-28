package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"MyRreader/internal/directsync"
	"MyRreader/internal/profiles"
	syncpkg "MyRreader/internal/sync"
	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) activeProfileID() string {
	if a.paths != nil && strings.TrimSpace(a.paths.ProfileID) != "" {
		return strings.TrimSpace(a.paths.ProfileID)
	}
	return profiles.DefaultProfileID
}

func (a *App) initDirectSync(profile *syncpkg.SyncProfile) {
	if a.paths == nil {
		return
	}
	if a.secretsStore == nil {
		a.secretsStore = secrets.NewStore(a.paths.SyncSecretsPath)
	}

	a.directMu.Lock()
	if a.directSecrets == nil {
		a.directSecrets = secrets.NewStore(a.paths.DirectSyncSecretsPath)
		legacyPath := filepath.Join(profiles.ProfileDir(a.paths.DataDir, profiles.DefaultProfileID), secrets.DefaultFileName)
		var legacyStore *secrets.Store
		if legacyPath == a.paths.SyncSecretsPath {
			legacyStore = a.secretsStore
		} else {
			legacyStore = secrets.NewStore(legacyPath)
		}
		_ = directsync.MigrateLegacySecrets(a.directSecrets, legacyStore)
	}
	if a.directHub == nil {
		a.directHub = directsync.NewHubCoordinator(directsync.DefaultHubDebounce, func(ctx context.Context) {
			a.runDirectHubAutoSync(ctx)
		})
	}
	if a.directProfileHubs == nil {
		a.directProfileHubs = make(map[string]*directsync.ProfileHubTarget)
	}
	if a.directPairing == nil {
		a.directPairing = directsync.NewPairingManager(a.directSecrets, nil)
		a.directPairing.SetOnPaired(func(client directsync.PairedClient) {
			a.onDirectClientPaired(client)
		})
	}
	a.directMu.Unlock()

	if profile != nil && a.shouldAutoStartDirectServer(profile) {
		_ = a.ensureDirectServerRunning(profile)
	}
}

func (a *App) shouldAutoStartDirectServer(activeProfile *syncpkg.SyncProfile) bool {
	if a.directPairing != nil && len(a.directPairing.ListClients()) > 0 {
		return true
	}
	if profileNeedsDirectServer(activeProfile) {
		return true
	}
	return a.otherProfileNeedsDirectServer(a.activeProfileID())
}

func (a *App) otherProfileNeedsDirectServer(excludeProfileID string) bool {
	if a.paths == nil || strings.TrimSpace(a.paths.DataDir) == "" {
		return false
	}
	reg, err := profiles.Load(a.paths.DataDir)
	if err != nil || reg == nil {
		return false
	}
	for _, prof := range reg.Profiles {
		if prof.ID == excludeProfileID {
			continue
		}
		spPath := filepath.Join(profiles.ProfileDir(a.paths.DataDir, prof.ID), syncpkg.DefaultProfileFileName)
		sp, err := syncpkg.LoadProfile(spPath)
		if err != nil {
			continue
		}
		if profileNeedsDirectServer(sp) {
			return true
		}
	}
	return false
}

func profileNeedsDirectServer(p *syncpkg.SyncProfile) bool {
	if p == nil {
		return false
	}
	if p.TransportParams != nil && p.TransportParams["lanEnabled"] == "true" {
		return true
	}
	return len(p.PairedDevices) > 0
}

func (a *App) resolveDirectProfileHub(profileID string) (*directsync.ProfileHubTarget, error) {
	if a.paths == nil {
		return nil, fmt.Errorf("directsync: paths not initialized")
	}
	pid := strings.TrimSpace(profileID)
	if pid == "" {
		pid = profiles.DefaultProfileID
	}
	if err := profiles.ValidateProfileID(pid); err != nil {
		return nil, fmt.Errorf("%w: %v", transport.ErrForbidden, err)
	}

	activeID := a.activeProfileID()
	if pid != activeID {
		reg, err := profiles.Load(a.paths.DataDir)
		if err != nil {
			return nil, fmt.Errorf("%w: load profiles: %v", transport.ErrForbidden, err)
		}
		if _, ok := profiles.Find(reg, pid); !ok {
			return nil, fmt.Errorf("%w: unknown profile %q", transport.ErrForbidden, pid)
		}
	}

	a.directMu.Lock()
	defer a.directMu.Unlock()
	if a.directProfileHubs == nil {
		a.directProfileHubs = make(map[string]*directsync.ProfileHubTarget)
	}
	if target, ok := a.directProfileHubs[pid]; ok && target != nil {
		return target, nil
	}

	var hubDir string
	var hub *directsync.HubCoordinator
	if pid == activeID {
		hubDir = a.paths.SyncHubDir
		hub = a.directHub
	} else {
		hubDir = filepath.Join(profiles.ProfileDir(a.paths.DataDir, pid), "sync_hub")
		hub = directsync.NewHubCoordinator(directsync.DefaultHubDebounce, nil)
	}
	store, err := transport.NewLocalFolderTransport(hubDir)
	if err != nil {
		if pid != activeID && hub != nil {
			hub.Close()
		}
		return nil, err
	}
	target := &directsync.ProfileHubTarget{
		ProfileID: pid,
		HubDir:    hubDir,
		Store:     store,
		Hub:       hub,
	}
	a.directProfileHubs[pid] = target
	return target, nil
}

func (a *App) closeDirectProfileHubs() {
	a.directMu.Lock()
	hubs := a.directProfileHubs
	a.directProfileHubs = nil
	activeHub := a.directHub
	a.directMu.Unlock()

	for _, target := range hubs {
		if target != nil && target.Hub != nil && target.Hub != activeHub {
			target.Hub.Close()
		}
	}
}

func (a *App) runDirectHubAutoSync(ctx context.Context) {
	if a.repo == nil {
		return
	}
	eng, err := a.requireSync()
	if err != nil || eng == nil || !eng.IsReady() {
		return
	}
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil || p == nil || p.ActiveTransport != syncpkg.TransportDirect {
		return
	}

	a.syncMu.Lock()
	if a.syncCancel != nil {
		a.syncMu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	a.syncCancel = cancel
	a.syncWG.Add(1)
	a.syncMu.Unlock()

	defer func() {
		cancel()
		a.syncMu.Lock()
		a.syncCancel = nil
		a.syncMu.Unlock()
		a.syncWG.Done()
	}()

	sum, sErr := eng.SyncAll(runCtx, "direct_hub")
	if sErr == nil && sum != nil && sum.FinishedAtMs > 0 {
		a.touchProfileLastSync(sum.FinishedAtMs)
	}
}

func (a *App) onDirectClientPaired(client directsync.PairedClient) {
	if client.EffectiveProfileID() != a.activeProfileID() {
		return
	}
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil || p == nil {
		return
	}
	replaced := false
	for i := range p.PairedDevices {
		if p.PairedDevices[i].DeviceID == client.DeviceID {
			p.PairedDevices[i] = syncpkg.PairedDevice{
				DeviceID:   client.DeviceID,
				Name:       client.Name,
				PairedAtMs: client.PairedAtMs,
			}
			replaced = true
			break
		}
	}
	if !replaced {
		p.PairedDevices = append(p.PairedDevices, syncpkg.PairedDevice{
			DeviceID:   client.DeviceID,
			Name:       client.Name,
			PairedAtMs: client.PairedAtMs,
		})
	}
	if p.ActiveTransport == "" || p.ActiveTransport == syncpkg.TransportDirect {
		p.ActiveTransport = syncpkg.TransportDirect
		if p.TransportParams == nil {
			p.TransportParams = map[string]string{}
		}
		p.TransportParams["lanEnabled"] = "true"
	}
	_ = a.saveAndApplySyncProfile(p)
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "direct:paired", client)
	}
}

func (a *App) ensureDirectServerRunning(profile *syncpkg.SyncProfile) error {
	if a.paths == nil {
		return nil
	}
	a.initDirectSync(nil)

	a.directMu.Lock()
	defer a.directMu.Unlock()
	if a.directServer != nil {
		if running, _, _ := a.directServer.AddrInfo(); running {
			return nil
		}
	}

	ifaces, err := directsync.SelectLANInterfaces()
	if err != nil {
		return err
	}
	sanIPs := make([]net.IP, 0, len(ifaces))
	for _, nic := range ifaces {
		sanIPs = append(sanIPs, nic.IP)
	}
	identity, err := directsync.LoadOrCreateIdentity(a.paths.DirectSyncDir, a.directSecrets, sanIPs)
	if err != nil {
		return err
	}
	if profile == nil {
		profile, _ = a.loadOrMigrateSyncProfile()
	}
	deviceID := ""
	if profile != nil {
		deviceID = profile.DeviceID
	}
	hostName, _ := os.Hostname()
	if strings.TrimSpace(hostName) == "" {
		hostName = "Компьютер «Источник»"
	}
	srv, err := directsync.NewServer(directsync.ServerConfig{
		DeviceID:      deviceID,
		DeviceName:    hostName,
		Identity:      identity,
		Pairing:       a.directPairing,
		Hub:           a.directHub,
		ResolveHub:    a.resolveDirectProfileHub,
		PreferredPort: directsync.DefaultPort,
	})
	if err != nil {
		return err
	}
	if err := srv.Start(); err != nil {
		return err
	}
	a.directServer = srv
	return nil
}

func (a *App) stopDirectServer() {
	a.directMu.Lock()
	srv := a.directServer
	a.directServer = nil
	a.directMu.Unlock()

	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Stop(ctx)
	}
}

func (a *App) isDirectServerRunning() bool {
	a.directMu.Lock()
	srv := a.directServer
	a.directMu.Unlock()
	if srv == nil {
		return false
	}
	running, _, _ := srv.AddrInfo()
	return running
}

func (a *App) directHubHasData() bool {
	if a.paths == nil || strings.TrimSpace(a.paths.SyncHubDir) == "" {
		return false
	}
	entries, err := os.ReadDir(a.paths.SyncHubDir)
	if err != nil {
		return false
	}
	return len(entries) > 0
}

// GetDirectSyncStatus returns the current LAN server, pairing session, and paired device status.
func (a *App) GetDirectSyncStatus() (DirectSyncStatusView, error) {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return DirectSyncStatusView{}, err
	}
	a.initDirectSync(nil)
	return a.buildDirectStatusView(p, ""), nil
}

// StartDirectPairing ensures the direct LAN server is listening and creates a 5-minute QR/code pairing session.
func (a *App) StartDirectPairing() (DirectSyncStatusView, error) {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return DirectSyncStatusView{}, err
	}
	a.initDirectSync(nil)
	if err := a.ensureDirectServerRunning(p); err != nil {
		return a.buildDirectStatusView(p, err.Error()), err
	}

	_, ip, port := a.directServer.AddrInfo()
	ifaces, _ := directsync.SelectLANInterfaces()
	sanIPs := make([]net.IP, 0, len(ifaces))
	for _, nic := range ifaces {
		sanIPs = append(sanIPs, nic.IP)
	}
	identity, err := directsync.LoadOrCreateIdentity(a.paths.DirectSyncDir, a.directSecrets, sanIPs)
	if err != nil {
		return a.buildDirectStatusView(p, err.Error()), err
	}
	hostName, _ := os.Hostname()
	if strings.TrimSpace(hostName) == "" {
		hostName = "Компьютер «Источник»"
	}
	if _, err := a.directPairing.StartSessionForProfile(a.activeProfileID(), ip, port, p.DeviceID, hostName, identity.Fingerprint); err != nil {
		return a.buildDirectStatusView(p, err.Error()), err
	}
	a.emitSyncProfileChanged()
	return a.buildDirectStatusView(p, ""), nil
}

// SetDirectLanEnabled toggles the background LAN listener for incoming phone connections.
func (a *App) SetDirectLanEnabled(enabled bool) (DirectSyncStatusView, error) {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return DirectSyncStatusView{}, err
	}
	a.initDirectSync(nil)
	if p.TransportParams == nil {
		p.TransportParams = map[string]string{}
	}
	if enabled {
		p.TransportParams["lanEnabled"] = "true"
		if err := a.ensureDirectServerRunning(p); err != nil {
			return a.buildDirectStatusView(p, err.Error()), err
		}
	} else {
		p.TransportParams["lanEnabled"] = "false"
		if !a.otherProfileNeedsDirectServer(a.activeProfileID()) {
			a.stopDirectServer()
		}
	}
	if err := a.saveAndApplySyncProfile(p); err != nil {
		return a.buildDirectStatusView(p, err.Error()), err
	}
	return a.buildDirectStatusView(p, ""), nil
}

// RevokeDirectDevice immediately revokes a paired phone's Bearer access and updates sync_profile.json.
func (a *App) RevokeDirectDevice(deviceID string) (DirectSyncStatusView, error) {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return DirectSyncStatusView{}, err
	}
	a.initDirectSync(nil)
	if a.directPairing != nil {
		if err := a.directPairing.RevokeForProfile(a.activeProfileID(), deviceID); err != nil {
			return a.buildDirectStatusView(p, err.Error()), err
		}
	}
	filtered := p.PairedDevices[:0]
	for _, d := range p.PairedDevices {
		if d.DeviceID != deviceID {
			filtered = append(filtered, d)
		}
	}
	p.PairedDevices = filtered
	if err := a.saveAndApplySyncProfile(p); err != nil {
		return a.buildDirectStatusView(p, err.Error()), err
	}
	return a.buildDirectStatusView(p, ""), nil
}

// ClearDirectHubCache removes the isolated data/sync_hub/ cache directory safely under HubCoordinator lock.
func (a *App) ClearDirectHubCache() (DirectSyncStatusView, error) {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return DirectSyncStatusView{}, err
	}
	if a.paths != nil && strings.TrimSpace(a.paths.SyncHubDir) != "" {
		a.initDirectSync(nil)
		a.directHub.Lock()
		entries, readErr := os.ReadDir(a.paths.SyncHubDir)
		if readErr == nil {
			for _, e := range entries {
				_ = os.RemoveAll(filepath.Join(a.paths.SyncHubDir, e.Name()))
			}
		}
		a.directHub.Unlock()
	}
	a.emitSyncProfileChanged()
	return a.buildDirectStatusView(p, ""), nil
}

func (a *App) buildDirectStatusView(p *syncpkg.SyncProfile, errMsg string) DirectSyncStatusView {
	hostName, _ := os.Hostname()
	if strings.TrimSpace(hostName) == "" {
		hostName = "Компьютер «Источник»"
	}
	view := DirectSyncStatusView{
		LanEnabled:    p != nil && p.TransportParams != nil && p.TransportParams["lanEnabled"] == "true",
		DeviceName:    hostName,
		PairedDevices: []syncpkg.PairedDevice{},
		HubHasData:    a.directHubHasData(),
		Error:         errMsg,
	}
	if p != nil {
		view.DeviceID = p.DeviceID
		if len(p.PairedDevices) > 0 {
			view.PairedDevices = append(view.PairedDevices, p.PairedDevices...)
		}
	}
	if len(view.PairedDevices) == 0 && a.directPairing != nil {
		for _, c := range a.directPairing.ListClientsForProfile(a.activeProfileID()) {
			view.PairedDevices = append(view.PairedDevices, syncpkg.PairedDevice{
				DeviceID:   c.DeviceID,
				Name:       c.Name,
				PairedAtMs: c.PairedAtMs,
			})
		}
	}
	a.directMu.Lock()
	srv := a.directServer
	a.directMu.Unlock()
	if srv != nil {
		running, ip, port := srv.AddrInfo()
		view.Running = running
		view.IP = ip
		view.Port = port
	}
	if a.directPairing != nil {
		if sess, ok := a.directPairing.ActiveSession(); ok {
			view.Code = sess.Code
			view.SAS = sess.SAS
			view.QRDataURL = sess.QRDataURL
			view.ExpiresAtMs = sess.ExpiresAt.UnixMilli()
		}
	}
	return view
}
