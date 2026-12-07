package nrpt

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	ole32                     = windows.NewLazySystemDLL("ole32.dll")
	procCoCreateInstance      = ole32.NewProc("CoCreateInstance")
	userenv                   = windows.NewLazySystemDLL("userenv.dll")
	procRefreshPolicyEx       = userenv.NewProc("RefreshPolicyEx")
	dnsapi                    = windows.NewLazySystemDLL("dnsapi.dll")
	procDnsFlushResolverCache = dnsapi.NewProc("DnsFlushResolverCache")

	clsidGroupPolicyObject = windows.GUID{Data1: 0xEA502722, Data2: 0xA23D, Data3: 0x11D1, Data4: [8]byte{0xA7, 0xD3, 0x00, 0x00, 0xF8, 0x75, 0x71, 0xE3}}
	iidGroupPolicyObject   = windows.GUID{Data1: 0xEA502723, Data2: 0xA23D, Data3: 0x11D1, Data4: [8]byte{0xA7, 0xD3, 0x00, 0x00, 0xF8, 0x75, 0x71, 0xE3}}
	// The registry client-side extension and the Administrative Templates snap-in, as gpedit records registry policy.
	registryExtension    = windows.GUID{Data1: 0x35378EAC, Data2: 0x683F, Data3: 0x11D2, Data4: [8]byte{0xA8, 0x9A, 0x00, 0xC0, 0x4F, 0xBB, 0xCF, 0xA2}}
	adminTemplatesSnapin = windows.GUID{Data1: 0x0F6B957E, Data2: 0x509E, Data3: 0x11D1, Data4: [8]byte{0xA7, 0xCC, 0x00, 0x00, 0xF8, 0x75, 0x71, 0xE3}}
)

const (
	clsctxInprocServer  = 0x1
	gpoOpenLoadRegistry = 0x1
	gpoSectionMachine   = 2
	rpForce             = 0x1
	pollInterval        = 500 * time.Millisecond
)

// groupPolicyObject mirrors the IGroupPolicyObject vtable up to the last method used.
type groupPolicyObject struct{ vtbl *groupPolicyObjectVtbl }

type groupPolicyObjectVtbl struct {
	QueryInterface, AddRef, Release                                             uintptr
	New, OpenDSGPO, OpenLocalMachineGPO, OpenRemoteMachineGPO, Save, Delete     uintptr
	GetName, GetDisplayName, SetDisplayName, GetPath, GetDSPath, GetFileSysPath uintptr
	GetRegistryKey                                                              uintptr
}

func (g *groupPolicyObject) call(method uintptr, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(method, append([]uintptr{uintptr(unsafe.Pointer(g))}, args...)...)
	if int32(hr) < 0 {
		return windows.Errno(hr)
	}
	return nil
}

// Apply makes the Local Group Policy Object hold exactly the desired managed rules, refreshes machine
// policy, waits until Windows has applied the result and flushes the DNS resolver cache.
// beforeSave runs only when the policy files are about to change.
func Apply(ctx context.Context, desired []Rule, beforeSave func() error) (changed bool, err error) {
	changed, err = updateLocalGPO(desired, beforeSave)
	if err != nil {
		return false, err
	}
	applied, err := AppliedRules()
	if err != nil {
		return changed, err
	}
	if !changed && SameManaged(applied, desired) {
		return false, nil
	}
	if r, _, e := procRefreshPolicyEx.Call(1, rpForce); r == 0 {
		return changed, fmt.Errorf("refresh machine policy: %w", e)
	}
	if err := waitApplied(ctx, desired); err != nil {
		return changed, err
	}
	// DnsFlushResolverCache is exported but undocumented; it is what ipconfig /flushdns uses.
	if r, _, e := procDnsFlushResolverCache.Call(); r == 0 {
		return changed, fmt.Errorf("flush DNS resolver cache: %w", e)
	}
	return changed, nil
}

func waitApplied(ctx context.Context, desired []Rule) error {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		applied, err := AppliedRules()
		if err != nil {
			return err
		}
		if SameManaged(applied, desired) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("group policy did not apply the NRPT rules (see the System event log, source GroupPolicy): %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func updateLocalGPO(desired []Rule, beforeSave func() error) (changed bool, err error) {
	// IGroupPolicyObject is apartment-threaded: every call must come from the thread that initialized COM.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && !errors.Is(err, syscall.Errno(windows.S_FALSE)) {
		return false, fmt.Errorf("initialize COM: %w", err)
	}
	defer windows.CoUninitialize()

	var gpo *groupPolicyObject
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidGroupPolicyObject)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidGroupPolicyObject)), uintptr(unsafe.Pointer(&gpo)))
	if int32(hr) < 0 {
		return false, fmt.Errorf("create GroupPolicyObject: %w", windows.Errno(hr))
	}
	defer syscall.SyscallN(gpo.vtbl.Release, uintptr(unsafe.Pointer(gpo)))

	if err := gpo.call(gpo.vtbl.OpenLocalMachineGPO, gpoOpenLoadRegistry); err != nil {
		return false, fmt.Errorf("open local group policy: %w", err)
	}
	var hkey windows.Handle
	if err := gpo.call(gpo.vtbl.GetRegistryKey, gpoSectionMachine, uintptr(unsafe.Pointer(&hkey))); err != nil {
		return false, fmt.Errorf("open local group policy registry: %w", err)
	}
	root := registry.Key(hkey)
	changed, err = syncRules(root, desired)
	// The key must be closed before Save, which serializes the hive to Registry.pol.
	if cerr := root.Close(); cerr != nil && err == nil {
		err = fmt.Errorf("close local group policy registry: %w", cerr)
	}
	if err != nil || !changed {
		return false, err
	}

	if err := beforeSave(); err != nil {
		return false, err
	}
	if err := gpo.call(gpo.vtbl.Save, 1, 1,
		uintptr(unsafe.Pointer(&registryExtension)), uintptr(unsafe.Pointer(&adminTemplatesSnapin))); err != nil {
		return false, fmt.Errorf("save local group policy: %w", err)
	}
	return true, nil
}
