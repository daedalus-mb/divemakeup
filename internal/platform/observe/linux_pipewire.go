//go:build linux

package observe

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"runtime"
	"strings"
	"structs"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	pwVersionStreamEvents  uint32 = 2
	pwDirectionInput       uint32 = 0
	pwStreamFlagAutoConn   uint32 = 1
	pwStreamFlagMapBuffers uint32 = 4

	pwStreamStateError       int32 = -1
	pwStreamStateUnconnected int32 = 0
	pwStreamStateConnecting  int32 = 1
	pwStreamStatePaused      int32 = 2
	pwStreamStateStreaming   int32 = 3

	// Cap SHM mapping size to 8K UHD 32-bit RGBA (~126.6 MiB) plus stride/alignment headroom.
	pwMaxSHMBufferBytes uint64 = 160 * 1024 * 1024
	pwMaxErrStrBytes    int    = 512
)

// Verified PipeWire 0.3 / SPA 0.2 LP64 struct layouts.
type spaHookRaw struct {
	_    structs.HostLayout
	Data [6]uintptr
}

type pwStreamEventsRaw struct {
	_            structs.HostLayout
	Version      uint32
	_            [4]byte
	Destroy      uintptr
	StateChanged uintptr
	ControlInfo  uintptr
	IOChanged    uintptr
	ParamChanged uintptr
	AddBuffer    uintptr
	RemoveBuffer uintptr
	Process      uintptr
	Drained      uintptr
	Command      uintptr
	TriggerDone  uintptr
}

type pwBufferRaw struct {
	_         structs.HostLayout
	Buffer    unsafe.Pointer
	UserData  uintptr
	Size      uint64
	Requested uint64
	Time      int64
}

type spaBufferRaw struct {
	_      structs.HostLayout
	NMetas uint32
	NDatas uint32
	Metas  unsafe.Pointer
	Datas  unsafe.Pointer
}

type spaDataRaw struct {
	_         structs.HostLayout
	Type      uint32
	Flags     uint32
	FD        int64
	MapOffset uint32
	MaxSize   uint32
	Data      unsafe.Pointer
	Chunk     unsafe.Pointer
}

type spaChunkRaw struct {
	_      structs.HostLayout
	Offset uint32
	Size   uint32
	Stride int32
	Flags  int32
}

// Compile-time ABI assertions across linux/amd64 and linux/arm64 (LP64).
var (
	_ [48 - unsafe.Sizeof(spaHookRaw{})]byte
	_ [unsafe.Sizeof(spaHookRaw{}) - 48]byte

	_ [96 - unsafe.Sizeof(pwStreamEventsRaw{})]byte
	_ [unsafe.Sizeof(pwStreamEventsRaw{}) - 96]byte
	_ [16 - unsafe.Offsetof(pwStreamEventsRaw{}.StateChanged)]byte
	_ [unsafe.Offsetof(pwStreamEventsRaw{}.StateChanged) - 16]byte
	_ [40 - unsafe.Offsetof(pwStreamEventsRaw{}.ParamChanged)]byte
	_ [unsafe.Offsetof(pwStreamEventsRaw{}.ParamChanged) - 40]byte
	_ [64 - unsafe.Offsetof(pwStreamEventsRaw{}.Process)]byte
	_ [unsafe.Offsetof(pwStreamEventsRaw{}.Process) - 64]byte

	_ [40 - unsafe.Sizeof(pwBufferRaw{})]byte
	_ [unsafe.Sizeof(pwBufferRaw{}) - 40]byte
	_ [24 - unsafe.Sizeof(spaBufferRaw{})]byte
	_ [unsafe.Sizeof(spaBufferRaw{}) - 24]byte
	_ [16 - unsafe.Offsetof(spaBufferRaw{}.Datas)]byte
	_ [unsafe.Offsetof(spaBufferRaw{}.Datas) - 16]byte

	_ [40 - unsafe.Sizeof(spaDataRaw{})]byte
	_ [unsafe.Sizeof(spaDataRaw{}) - 40]byte
	_ [8 - unsafe.Offsetof(spaDataRaw{}.FD)]byte
	_ [unsafe.Offsetof(spaDataRaw{}.FD) - 8]byte
	_ [24 - unsafe.Offsetof(spaDataRaw{}.Data)]byte
	_ [unsafe.Offsetof(spaDataRaw{}.Data) - 24]byte
	_ [32 - unsafe.Offsetof(spaDataRaw{}.Chunk)]byte
	_ [unsafe.Offsetof(spaDataRaw{}.Chunk) - 32]byte

	_ [16 - unsafe.Sizeof(spaChunkRaw{})]byte
	_ [unsafe.Sizeof(spaChunkRaw{}) - 16]byte
)

type pipewireSyms struct {
	once    sync.Once
	initErr error

	pwInit                func(argc uintptr, argv uintptr)
	pwThreadLoopNew       func(name *byte, props uintptr) uintptr
	pwThreadLoopGetLoop   func(loop uintptr) uintptr
	pwThreadLoopStart     func(loop uintptr) int32
	pwThreadLoopStop      func(loop uintptr)
	pwThreadLoopLock      func(loop uintptr)
	pwThreadLoopUnlock    func(loop uintptr)
	pwThreadLoopDestroy   func(loop uintptr)
	pwContextNew          func(loop uintptr, props uintptr, userDataSize uintptr) uintptr
	pwContextConnectFD    func(ctx uintptr, fd int32, props uintptr, userDataSize uintptr) uintptr
	pwContextDestroy      func(ctx uintptr)
	pwCoreDisconnect      func(core uintptr) int32
	pwPropertiesNewString func(str *byte) uintptr
	pwStreamNew           func(core uintptr, name *byte, props uintptr) uintptr
	pwStreamAddListener   func(stream uintptr, listener *spaHookRaw, events *pwStreamEventsRaw, data uintptr)
	pwStreamConnect       func(stream uintptr, dir uint32, targetID uint32, flags uint32, params *uintptr, nParams uint32) int32
	pwStreamDisconnect    func(stream uintptr) int32
	pwStreamDestroy       func(stream uintptr)
	pwStreamDequeueBuffer func(stream uintptr) unsafe.Pointer
	pwStreamQueueBuffer   func(stream uintptr, buf unsafe.Pointer) int32
	pwStreamUpdateParams  func(stream uintptr, params *uintptr, nParams uint32) int32
}

var (
	globalPWSyms   pipewireSyms
	pwCBOnce       sync.Once
	pwCBStatePtr   uintptr
	pwCBParamPtr   uintptr
	pwCBProcessPtr uintptr
	pwStreamSeq    atomic.Uintptr
	pwStreams      sync.Map // uintptr handleID -> *pwStream
)

func (s *pipewireSyms) init() error {
	s.once.Do(func() {
		lib, err := purego.Dlopen("libpipewire-0.3.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			s.initErr = fmt.Errorf("portal screencast: dlopen libpipewire-0.3.so.0: %w", err)
			return
		}
		err = errors.Join(
			registerLibFuncSafe(&s.pwInit, lib, "pw_init"),
			registerLibFuncSafe(&s.pwThreadLoopNew, lib, "pw_thread_loop_new"),
			registerLibFuncSafe(&s.pwThreadLoopGetLoop, lib, "pw_thread_loop_get_loop"),
			registerLibFuncSafe(&s.pwThreadLoopStart, lib, "pw_thread_loop_start"),
			registerLibFuncSafe(&s.pwThreadLoopStop, lib, "pw_thread_loop_stop"),
			registerLibFuncSafe(&s.pwThreadLoopLock, lib, "pw_thread_loop_lock"),
			registerLibFuncSafe(&s.pwThreadLoopUnlock, lib, "pw_thread_loop_unlock"),
			registerLibFuncSafe(&s.pwThreadLoopDestroy, lib, "pw_thread_loop_destroy"),
			registerLibFuncSafe(&s.pwContextNew, lib, "pw_context_new"),
			registerLibFuncSafe(&s.pwContextConnectFD, lib, "pw_context_connect_fd"),
			registerLibFuncSafe(&s.pwContextDestroy, lib, "pw_context_destroy"),
			registerLibFuncSafe(&s.pwCoreDisconnect, lib, "pw_core_disconnect"),
			registerLibFuncSafe(&s.pwPropertiesNewString, lib, "pw_properties_new_string"),
			registerLibFuncSafe(&s.pwStreamNew, lib, "pw_stream_new"),
			registerLibFuncSafe(&s.pwStreamAddListener, lib, "pw_stream_add_listener"),
			registerLibFuncSafe(&s.pwStreamConnect, lib, "pw_stream_connect"),
			registerLibFuncSafe(&s.pwStreamDisconnect, lib, "pw_stream_disconnect"),
			registerLibFuncSafe(&s.pwStreamDestroy, lib, "pw_stream_destroy"),
			registerLibFuncSafe(&s.pwStreamDequeueBuffer, lib, "pw_stream_dequeue_buffer"),
			registerLibFuncSafe(&s.pwStreamQueueBuffer, lib, "pw_stream_queue_buffer"),
			registerLibFuncSafe(&s.pwStreamUpdateParams, lib, "pw_stream_update_params"),
		)
		if err != nil {
			s.initErr = fmt.Errorf("portal screencast: %w", err)
			return
		}
		s.pwInit(0, 0)
		initPWCallbacksOnce()
	})
	return s.initErr
}

func initPWCallbacksOnce() {
	pwCBOnce.Do(func() {
		pwCBStatePtr = purego.NewCallback(onPWStateChanged)
		pwCBParamPtr = purego.NewCallback(onPWParamChanged)
		pwCBProcessPtr = purego.NewCallback(onPWProcess)
	})
}

type pwSessionCloser interface {
	Err() error
	Close() error
}

type pwStreamConsumer interface {
	LatestFrame() (*image.RGBA, error)
	WaitFirstFrame(ctx context.Context) error
	Err() error
	Close() error
}

// pwSession owns ONE pw_thread_loop, ONE pw_context, and ONE pw_core shared by all streams
// belonging to a single XDG Portal ScreenCast session (never duping portalFD across cores).
type pwSession struct {
	syms    *pipewireSyms
	loop    uintptr
	pwCtx   uintptr
	core    uintptr
	started bool

	mu        sync.Mutex
	streams   []*pwStream
	closed    bool
	closeOnce sync.Once
}

func (s *pwSession) Err() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	streams := make([]*pwStream, len(s.streams))
	copy(streams, s.streams)
	s.mu.Unlock()
	for _, st := range streams {
		if err := st.Err(); err != nil {
			return err
		}
	}
	return nil
}

func (s *pwSession) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		streams := s.streams
		s.streams = nil
		started := s.started
		s.mu.Unlock()

		for _, st := range streams {
			st.markClosed()
		}

		// Lock order matches PipeWire callbacks: pwThreadLoopLock -> stream.mu.
		if s.loop != 0 {
			s.syms.pwThreadLoopLock(s.loop)
		}
		for _, st := range streams {
			if st.stream != 0 {
				s.syms.pwStreamDisconnect(st.stream)
				s.syms.pwStreamDestroy(st.stream)
				st.stream = 0
			}
		}
		if s.core != 0 {
			s.syms.pwCoreDisconnect(s.core)
			s.core = 0
		}
		if s.pwCtx != 0 {
			s.syms.pwContextDestroy(s.pwCtx)
			s.pwCtx = 0
		}
		if s.loop != 0 {
			s.syms.pwThreadLoopUnlock(s.loop)
			if started {
				s.syms.pwThreadLoopStop(s.loop)
			}
			s.syms.pwThreadLoopDestroy(s.loop)
			s.loop = 0
		}

		for _, st := range streams {
			pwStreams.Delete(st.handleID)
			runtime.KeepAlive(st.hook)
			runtime.KeepAlive(st.events)
		}
	})
	return nil
}

type pwStream struct {
	handleID  uintptr
	displayID string
	syms      *pipewireSyms
	stream    uintptr
	hook      *spaHookRaw
	events    *pwStreamEventsRaw

	mu           sync.Mutex
	format       uint32
	width        uint32
	height       uint32
	latestFrame  *image.RGBA
	decodeBuf    *image.RGBA
	spareBuf     *image.RGBA
	pinnedFrame  *image.RGBA
	streamErr    error
	closed       bool
	firstFrameCh chan struct{}
	firstOnce    sync.Once
	errOnce      sync.Once
	errCh        chan struct{}
}

func lookupPWStream(id uintptr) *pwStream {
	v, ok := pwStreams.Load(id)
	if !ok {
		return nil
	}
	return v.(*pwStream)
}

func readCStringBounded(ptr unsafe.Pointer, maxLen int) string {
	if ptr == nil || maxLen <= 0 {
		return ""
	}
	buf := make([]byte, 0, min(maxLen, 128))
	for i := 0; i < maxLen; i++ {
		b := *(*byte)(unsafe.Add(ptr, i))
		if b == 0 {
			break
		}
		buf = append(buf, b)
	}
	return strings.TrimSpace(string(buf))
}

func (s *pwStream) recordError(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if s.streamErr == nil {
		s.streamErr = err
	}
	s.mu.Unlock()
	s.errOnce.Do(func() { close(s.errCh) })
}

func (s *pwStream) markClosed() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

func onPWStateChanged(data uintptr, oldState, newState int32, errStr unsafe.Pointer) {
	s := lookupPWStream(data)
	if s == nil {
		return
	}
	if newState == pwStreamStateError {
		msg := readCStringBounded(errStr, pwMaxErrStrBytes)
		if msg == "" {
			msg = "stream entered error state"
		}
		s.recordError(fmt.Errorf("portal screencast: pipewire stream error: %s", msg))
	}
}

func onPWParamChanged(data uintptr, id uint32, paramPtr unsafe.Pointer) {
	if id != spaParamFormat || paramPtr == nil {
		return
	}
	s := lookupPWStream(data)
	if s == nil {
		return
	}
	hdr := unsafe.Slice((*byte)(paramPtr), 8)
	podSize := uint32(hdr[0]) | uint32(hdr[1])<<8 | uint32(hdr[2])<<16 | uint32(hdr[3])<<24
	if podSize < 8 || podSize > 65536 {
		return
	}
	podCopy := make([]byte, 8+int(podSize))
	copy(podCopy, unsafe.Slice((*byte)(paramPtr), len(podCopy)))

	format, width, height, err := ParseVideoFormatPod(podCopy)
	if err != nil {
		return
	}
	bufPod, err := BuildSHMBuffersPod(width, height, format)
	if err != nil || len(bufPod) == 0 {
		if err != nil {
			s.recordError(fmt.Errorf("portal screencast: pipewire stream error: %w", err))
		}
		return
	}

	s.mu.Lock()
	if s.closed || s.streamErr != nil {
		s.mu.Unlock()
		return
	}
	s.format = format
	s.width = width
	s.height = height
	streamPtr := s.stream
	s.mu.Unlock()

	if streamPtr == 0 {
		return
	}
	podAddr := uintptr(unsafe.Pointer(&bufPod[0]))
	s.syms.pwStreamUpdateParams(streamPtr, &podAddr, 1)
	runtime.KeepAlive(bufPod)
}

func (s *pwStream) takeDecodeBuf() *image.RGBA {
	s.mu.Lock()
	dst := s.decodeBuf
	s.decodeBuf = nil
	s.mu.Unlock()
	return dst
}

func (s *pwStream) publishFrame(dst *image.RGBA) {
	s.mu.Lock()
	if s.closed || s.streamErr != nil {
		if s.decodeBuf == nil {
			s.decodeBuf = dst
		}
		s.mu.Unlock()
		return
	}
	prev := s.latestFrame
	s.latestFrame = dst
	switch {
	case prev != nil && prev != s.pinnedFrame:
		s.decodeBuf = prev
	case s.spareBuf != nil && s.spareBuf != s.pinnedFrame:
		s.decodeBuf = s.spareBuf
		s.spareBuf = prev
	default:
		// Reader currently holds prev pinned for copying; next frame allocates only if reader is still mid-copy.
		s.decodeBuf = nil
	}
	s.mu.Unlock()
	s.firstOnce.Do(func() { close(s.firstFrameCh) })
}

func onPWProcess(data uintptr) {
	s := lookupPWStream(data)
	if s == nil {
		return
	}
	s.mu.Lock()
	streamPtr := s.stream
	format := s.format
	width := s.width
	height := s.height
	closed := s.closed
	hasErr := s.streamErr != nil
	s.mu.Unlock()
	if closed || hasErr || streamPtr == 0 {
		return
	}

	bufPtr := s.syms.pwStreamDequeueBuffer(streamPtr)
	if bufPtr == nil {
		return
	}
	queued := false
	defer func() {
		if !queued {
			s.syms.pwStreamQueueBuffer(streamPtr, bufPtr)
		}
	}()

	if width == 0 || height == 0 || width > spaMaxVideoDim || height > spaMaxVideoDim {
		return
	}
	if uint64(width)*uint64(height) > spaMaxFramePixels {
		return
	}
	pwBuf := (*pwBufferRaw)(bufPtr)
	if pwBuf.Buffer == nil {
		return
	}
	spaBuf := (*spaBufferRaw)(pwBuf.Buffer)
	if spaBuf.NDatas == 0 || spaBuf.Datas == nil {
		return
	}
	d := (*spaDataRaw)(spaBuf.Datas)
	if d.Chunk == nil {
		return
	}
	chunk := (*spaChunkRaw)(d.Chunk)
	if chunk.Size == 0 {
		return
	}

	bpp, ok := pipeWireBytesPerPixel(format)
	if !ok {
		return
	}
	stride := uint32(width) * bpp
	if chunk.Stride > 0 {
		stride = uint32(chunk.Stride)
	}
	minRow := uint64(width) * uint64(bpp)
	if uint64(stride) < minRow {
		return
	}
	required := uint64(height-1)*uint64(stride) + minRow
	if required > pwMaxSHMBufferBytes || required > uint64(chunk.Size) {
		return
	}

	var src []byte
	var unmap []byte
	if d.Data != nil {
		bufLen := uint64(d.MaxSize)
		if bufLen == 0 {
			bufLen = uint64(chunk.Offset) + uint64(chunk.Size)
		}
		if bufLen > pwMaxSHMBufferBytes || uint64(chunk.Offset)+uint64(chunk.Size) > bufLen {
			return
		}
		full := unsafe.Slice((*byte)(d.Data), int(bufLen))
		src = full[chunk.Offset : chunk.Offset+chunk.Size]
	} else if d.Type == spaDataMemFd && d.FD >= 0 {
		if d.MaxSize == 0 || uint64(d.MaxSize) > pwMaxSHMBufferBytes {
			return
		}
		if uint64(chunk.Offset)+uint64(chunk.Size) > uint64(d.MaxSize) {
			return
		}
		pageSize := int64(os.Getpagesize())
		baseOff := (int64(d.MapOffset) / pageSize) * pageSize
		delta := int64(d.MapOffset) - baseOff
		mapLen := int(delta) + int(d.MaxSize)
		if mapLen <= 0 || uint64(mapLen) > pwMaxSHMBufferBytes+uint64(pageSize) {
			return
		}
		mapped, err := syscall.Mmap(int(d.FD), baseOff, mapLen, syscall.PROT_READ, syscall.MAP_SHARED)
		if err != nil {
			return
		}
		unmap = mapped
		start := int(delta) + int(chunk.Offset)
		end := start + int(chunk.Size)
		src = mapped[start:end]
	} else {
		return
	}

	dst := s.takeDecodeBuf()
	img, err := convertPipeWireFrameInto(dst, format, width, height, stride, src)
	if unmap != nil {
		_ = syscall.Munmap(unmap)
	}
	// Return the PipeWire buffer promptly after copying into our private double buffer.
	s.syms.pwStreamQueueBuffer(streamPtr, bufPtr)
	queued = true

	if err != nil {
		if dst != nil {
			s.mu.Lock()
			if s.decodeBuf == nil {
				s.decodeBuf = dst
			}
			s.mu.Unlock()
		}
		return
	}
	s.publishFrame(img)
}

// connectPipeWireSession takes unconditional ownership of pwFD:
// - If validation or initialization fails BEFORE pw_context_connect_fd, pwFD is closed here.
// - Once pw_context_connect_fd is called, libpipewire owns and closes pwFD on both success and failure.
func connectPipeWireSession(ctx context.Context, pwFD int, targets []portalStreamMeta) (pwSessionCloser, []pwStreamConsumer, error) {
	closePreConnectFD := func() {
		if pwFD >= 0 {
			_ = syscall.Close(pwFD)
			pwFD = -1
		}
	}
	if err := ctx.Err(); err != nil {
		closePreConnectFD()
		return nil, nil, fmt.Errorf("portal screencast: %w", err)
	}
	if pwFD < 0 {
		return nil, nil, errors.New("portal screencast: invalid PipeWire remote FD")
	}
	if len(targets) == 0 {
		closePreConnectFD()
		return nil, nil, errors.New("portal screencast: no PipeWire streams to connect")
	}
	if err := globalPWSyms.init(); err != nil {
		closePreConnectFD()
		return nil, nil, err
	}

	loopName := append([]byte("dive-observe"), 0)
	loop := globalPWSyms.pwThreadLoopNew(&loopName[0], 0)
	runtime.KeepAlive(loopName)
	if loop == 0 {
		closePreConnectFD()
		return nil, nil, errors.New("portal screencast: pipewire pw_thread_loop_new failed")
	}
	pwLoop := globalPWSyms.pwThreadLoopGetLoop(loop)
	pwCtx := globalPWSyms.pwContextNew(pwLoop, 0, 0)
	if pwCtx == 0 {
		globalPWSyms.pwThreadLoopDestroy(loop)
		closePreConnectFD()
		return nil, nil, errors.New("portal screencast: pipewire pw_context_new failed")
	}

	// Transfer FD ownership directly to libpipewire: NEVER close pwFD after calling pw_context_connect_fd.
	fdForPW := int32(pwFD)
	pwFD = -1
	globalPWSyms.pwThreadLoopLock(loop)
	core := globalPWSyms.pwContextConnectFD(pwCtx, fdForPW, 0, 0)
	if core == 0 {
		globalPWSyms.pwContextDestroy(pwCtx)
		globalPWSyms.pwThreadLoopUnlock(loop)
		globalPWSyms.pwThreadLoopDestroy(loop)
		return nil, nil, errors.New("portal screencast: pipewire pw_context_connect_fd failed")
	}

	sess := &pwSession{
		syms:    &globalPWSyms,
		loop:    loop,
		pwCtx:   pwCtx,
		core:    core,
		streams: make([]*pwStream, 0, len(targets)),
	}
	consumers := make([]pwStreamConsumer, 0, len(targets))

	enumPod := BuildVideoEnumFormatPod(1280, 720, 30)
	for _, target := range targets {
		propStr := append([]byte("media.type=Video media.category=Capture media.role=Screen"), 0)
		props := globalPWSyms.pwPropertiesNewString(&propStr[0])
		runtime.KeepAlive(propStr)

		streamName := append([]byte("dive-observe-stream-"+target.displayID), 0)
		stream := globalPWSyms.pwStreamNew(core, &streamName[0], props)
		runtime.KeepAlive(streamName)
		if stream == 0 {
			globalPWSyms.pwThreadLoopUnlock(loop)
			_ = sess.Close()
			return nil, nil, fmt.Errorf("portal screencast: pipewire pw_stream_new failed (display %s)", target.displayID)
		}

		handleID := pwStreamSeq.Add(1)
		st := &pwStream{
			handleID:  handleID,
			displayID: target.displayID,
			syms:      &globalPWSyms,
			stream:    stream,
			hook:      &spaHookRaw{},
			events: &pwStreamEventsRaw{
				Version:      pwVersionStreamEvents,
				StateChanged: pwCBStatePtr,
				ParamChanged: pwCBParamPtr,
				Process:      pwCBProcessPtr,
			},
			firstFrameCh: make(chan struct{}),
			errCh:        make(chan struct{}),
		}
		sess.streams = append(sess.streams, st)
		consumers = append(consumers, st)
		pwStreams.Store(handleID, st)
		globalPWSyms.pwStreamAddListener(stream, st.hook, st.events, handleID)

		enumAddr := uintptr(unsafe.Pointer(&enumPod[0]))
		rc := globalPWSyms.pwStreamConnect(
			stream,
			pwDirectionInput,
			target.nodeID,
			pwStreamFlagAutoConn|pwStreamFlagMapBuffers,
			&enumAddr,
			1,
		)
		runtime.KeepAlive(enumPod)
		if rc < 0 {
			globalPWSyms.pwThreadLoopUnlock(loop)
			_ = sess.Close()
			return nil, nil, fmt.Errorf("portal screencast: pipewire pw_stream_connect failed (display %s rc=%d)", target.displayID, rc)
		}
	}
	globalPWSyms.pwThreadLoopUnlock(loop)

	if rc := globalPWSyms.pwThreadLoopStart(loop); rc < 0 {
		_ = sess.Close()
		return nil, nil, fmt.Errorf("portal screencast: pipewire pw_thread_loop_start failed (rc=%d)", rc)
	}
	sess.mu.Lock()
	sess.started = true
	sess.mu.Unlock()
	return sess, consumers, nil
}

func (s *pwStream) Err() error {
	s.mu.Lock()
	err := s.streamErr
	s.mu.Unlock()
	return err
}

func (s *pwStream) LatestFrame() (*image.RGBA, error) {
	s.mu.Lock()
	if s.streamErr != nil {
		err := s.streamErr
		s.mu.Unlock()
		return nil, err
	}
	if s.closed {
		s.mu.Unlock()
		return nil, errors.New("portal screencast: pipewire stream closed")
	}
	src := s.latestFrame
	if src == nil {
		s.mu.Unlock()
		return nil, nil
	}
	s.pinnedFrame = src
	s.mu.Unlock()

	clone := image.NewRGBA(src.Rect)
	copy(clone.Pix, src.Pix)

	s.mu.Lock()
	if s.pinnedFrame == src {
		s.pinnedFrame = nil
	}
	if src != s.latestFrame && s.spareBuf == nil {
		s.spareBuf = src
	}
	err := s.streamErr
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return clone, nil
}

func (s *pwStream) WaitFirstFrame(ctx context.Context) error {
	select {
	case <-s.firstFrameCh:
		if err := s.Err(); err != nil {
			return err
		}
		return nil
	case <-s.errCh:
		if err := s.Err(); err != nil {
			return err
		}
		return errors.New("portal screencast: pipewire stream error: failed before first frame")
	case <-ctx.Done():
		return fmt.Errorf("portal screencast: %w", ctx.Err())
	}
}

// Close marks this stream closed; underlying PipeWire resources are owned and released by pwSession.Close.
func (s *pwStream) Close() error {
	s.markClosed()
	return nil
}
