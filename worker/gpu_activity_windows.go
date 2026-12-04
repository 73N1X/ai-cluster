//go:build windows && amd64

package main

import (
	"ai-cluster/ipc"
	"context"
	"os"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var activityPDH = windows.NewLazySystemDLL("pdh.dll")

var activityOpenQuery = activityPDH.NewProc("PdhOpenQueryW")

var activityAddCounter = activityPDH.NewProc("PdhAddEnglishCounterW")

var activityCollect = activityPDH.NewProc("PdhCollectQueryData")

var activityFormattedArray = activityPDH.NewProc("PdhGetFormattedCounterArrayW")

var activityCloseQuery = activityPDH.NewProc("PdhCloseQuery")

const activityPDHMoreData = 0x800007D2
const activityPDHDouble = 0x00000200

type activityPDHItem struct {
	Name    *uint16
	Status  uint32
	Padding uint32
	Value   float64
}

var _ [24 - int(unsafe.Sizeof(activityPDHItem{}))]byte
var _ [int(unsafe.Sizeof(activityPDHItem{})) - 24]byte

type gpuActivityQuery struct {
	query   uintptr
	counter uintptr
}

func openGPUActivityQuery() *gpuActivityQuery {

	for _, proc := range []*windows.LazyProc{
		activityOpenQuery,
		activityAddCounter,
		activityCollect,
		activityFormattedArray,
		activityCloseQuery,
	} {

		if proc.Find() != nil {
			return nil
		}
	}

	query := &gpuActivityQuery{}

	rc, _, _ := activityOpenQuery.Call(
		0,
		0,
		uintptr(unsafe.Pointer(&query.query)),
	)

	if uint32(rc) != 0 || query.query == 0 {
		return nil
	}

	path, err := windows.UTF16PtrFromString(
		`\GPU Engine(*)\Utilization Percentage`,
	)

	if err != nil {
		query.close()
		return nil
	}

	rc, _, _ = activityAddCounter.Call(
		query.query,
		uintptr(unsafe.Pointer(path)),
		0,
		uintptr(unsafe.Pointer(&query.counter)),
	)

	runtime.KeepAlive(path)

	if uint32(rc) != 0 {
		query.close()
		return nil
	}

	// Rate counters require an initial sample.
	rc, _, _ = activityCollect.Call(query.query)

	if uint32(rc) != 0 {
		query.close()
		return nil
	}

	return query
}

func (q *gpuActivityQuery) close() {

	if q != nil && q.query != 0 {

		activityCloseQuery.Call(q.query)

		q.query = 0
		q.counter = 0
	}
}

func readActivityCounterName(
	name *uint16,
	base uintptr,
	length uintptr,
) string {

	address := uintptr(unsafe.Pointer(name))

	if address < base ||
		address >= base+length ||
		address%2 != 0 {

		return ""
	}

	available := (base + length - address) / 2

	if available > 1024 {
		available = 1024
	}

	data := unsafe.Slice(
		name, int(available),
	)

	for i, value := range data {

		if value == 0 {

			return windows.UTF16ToString(
				data[:i],
			)
		}
	}

	return ""
}

func (q *gpuActivityQuery) read() (
	[]gpuEngineReading,
	bool,
) {

	rc, _, _ := activityCollect.Call(q.query)

	if uint32(rc) != 0 {
		return nil, false
	}

	var size, count uint32

	rc, _, _ = activityFormattedArray.Call(
		q.counter,
		activityPDHDouble,
		uintptr(unsafe.Pointer(&size)),
		uintptr(unsafe.Pointer(&count)),
		0,
	)

	if uint32(rc) != activityPDHMoreData ||
		size == 0 ||
		size > 16*1024*1024 {

		return nil, false
	}

	// uint64 backing guarantees native alignment.
	buffer := make([]uint64, (size+7)/8)

	allocated := uint32(len(buffer) * 8)
	size = allocated

	rc, _, _ = activityFormattedArray.Call(
		q.counter,
		activityPDHDouble,
		uintptr(unsafe.Pointer(&size)),
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&buffer[0])),
	)

	if uint32(rc) != 0 ||
		count > 65536 ||
		size > allocated ||
		uint64(count)*24 > uint64(size) {

		return nil, false
	}

	items := unsafe.Slice(
		(*activityPDHItem)(
			unsafe.Pointer(&buffer[0]),
		),
		int(count),
	)

	result := make(
		[]gpuEngineReading, 0, len(items),
	)

	base := uintptr(
		unsafe.Pointer(&buffer[0]),
	)

	for _, item := range items {

		// PDH_CSTATUS_VALID_DATA / NEW_DATA.
		if item.Status != 0 &&
			item.Status != 1 {

			continue
		}

		name := readActivityCounterName(
			item.Name,
			base,
			uintptr(size),
		)

		if name == "" {
			continue
		}

		result = append(
			result,
			gpuEngineReading{
				Instance:    name,
				Utilization: item.Value,
			},
		)
	}

	runtime.KeepAlive(buffer)

	return result, true
}

func gpuActivityProcessCreation(
	pid uint32,
) (uint64, bool) {

	handle, err := windows.OpenProcess(
		windows.PROCESS_QUERY_LIMITED_INFORMATION,
		false,
		pid,
	)

	if err != nil {
		return 0, false
	}

	defer windows.CloseHandle(handle)

	var creation, exit, kernel, user windows.Filetime

	if err := windows.GetProcessTimes(
		handle,
		&creation,
		&exit,
		&kernel,
		&user,
	); err != nil {

		return 0, false
	}

	if exit.HighDateTime != 0 ||
		exit.LowDateTime != 0 {

		return 0, false
	}

	stamp := uint64(creation.HighDateTime)<<32 |
		uint64(creation.LowDateTime)

	return stamp, stamp != 0
}

func validatedWorkerProcessTree(
	root uint32,
	parents map[uint32]uint32,
) (map[uint32]bool, bool) {

	candidates := workerProcessTree(
		root, parents,
	)

	timestamps := make(map[uint32]uint64)

	for pid := range candidates {

		stamp, ok :=
			gpuActivityProcessCreation(pid)

		if !ok {
			return nil, false
		}

		timestamps[pid] = stamp
	}

	for pid := range candidates {

		if pid == root {
			continue
		}

		parent := parents[pid]

		parentTime, exists :=
			timestamps[parent]

		if !exists ||
			timestamps[pid] < parentTime {

			return nil, false
		}
	}

	return candidates, true
}

func snapshotGPUActivityProcesses() (
	map[uint32]uint32,
	bool,
) {

	snapshot, err :=
		windows.CreateToolhelp32Snapshot(
			windows.TH32CS_SNAPPROCESS,
			0,
		)

	if err != nil {
		return nil, false
	}

	defer windows.CloseHandle(snapshot)

	entry := windows.ProcessEntry32{}

	entry.Size = uint32(
		unsafe.Sizeof(entry),
	)

	if err := windows.Process32First(
		snapshot, &entry,
	); err != nil {

		return nil, false
	}

	parents := make(map[uint32]uint32)

	for {

		parents[entry.ProcessID] =
			entry.ParentProcessID

		err := windows.Process32Next(
			snapshot, &entry,
		)

		if err == windows.ERROR_NO_MORE_FILES {
			break
		}

		if err != nil {
			return nil, false
		}
	}

	if _, exists := parents[uint32(os.Getpid())]; !exists {
		return nil, false
	}

	return parents, true
}

func runGPUActivitySampler(
	ctx context.Context,
	hardware *hardwareCache,
) {

	var query *gpuActivityQuery

	defer func() {

		if query != nil {
			query.close()
		}
	}()

	var nextAttempt time.Time

	runHardwareLoop(
		ctx,
		time.Second,
		func() {

			if query == nil {

				if time.Now().Before(nextAttempt) {
					return
				}

				query = openGPUActivityQuery()

				nextAttempt = time.Now().Add(
					30 * time.Second,
				)

				return
			}

			readings, ok := query.read()

			if !ok {

				query.close()
				query = nil

				hardware.live.mu.Lock()
				hardware.live.activity = nil
				hardware.live.mu.Unlock()

				nextAttempt = time.Now().Add(
					10 * time.Second,
				)

				return
			}

			parents, ok :=
				snapshotGPUActivityProcesses()

			var activity *ipc.GPUActivitySnapshot

			if ok {

				owned, ownershipValid :=
					validatedWorkerProcessTree(
						uint32(os.Getpid()),
						parents,
					)

				if !ownershipValid {
					owned = nil
				}

				activity = summarizeGPUActivity(
					readings,
					owned,
					parents,
					time.Now(),
				)
			}

			hardware.live.mu.Lock()
			hardware.live.activity = activity
			hardware.live.mu.Unlock()
		},
	)
}
