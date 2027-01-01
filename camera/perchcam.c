// The camera of the tablet as a webcam of Windows 11.
//
// Windows loads this into its own camera service, "Frame Server", when an app opens the camera. Perch hands over
// the pictures through a named pipe, and this gives them to Windows in the shape it wants.
//
// Modelled on VCamSample by Simon Mourier (MIT), https://github.com/smourier/VCamSample.

#define COBJMACROS
#define INITGUID
#include <windows.h>
#include <initguid.h>
#include <mfapi.h>
#include <mferror.h>
#include <mfidl.h>
#include <mfobjects.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define W 1280
#define H 720
#define FRAME (W * H * 3 / 2)
#define PIPE L"\\\\.\\pipe\\PerchCamera"
#define LOG L"\\\\.\\pipe\\PerchCameraLog"

// {7C1E6A52-0F3B-4D58-9E0A-5B2C6D8F1A47}, the same as in camera_windows.go
DEFINE_GUID(CLSID_Perch, 0x7c1e6a52, 0x0f3b, 0x4d58, 0x9e, 0x0a, 0x5b, 0x2c, 0x6d, 0x8f, 0x1a, 0x47);

// What mingw's headers don't have yet.
DEFINE_GUID(IID_Stream2, 0xc5bc37d6, 0x75c7, 0x46a1, 0xa1, 0x32, 0x81, 0xb5, 0xf7, 0x23, 0xc2, 0x0f);
DEFINE_GUID(IID_AllocatorControl, 0xda62b958, 0x3a38, 0x4a97, 0xbd, 0x27, 0x14, 0x9c, 0x64, 0x0c, 0x07, 0x71);
DEFINE_GUID(IID_Ks, 0x28f54685, 0x06fd, 0x11d2, 0xb2, 0x7a, 0x00, 0xa0, 0xc9, 0x22, 0x31, 0x96);
DEFINE_GUID(A_STREAM_CATEGORY, 0x2939e7b8, 0xa62e, 0x4579, 0xb6, 0x74, 0xd4, 0x07, 0x3d, 0xfa, 0xbb, 0xba);
DEFINE_GUID(A_STREAM_ID, 0x11bd5120, 0xd124, 0x446b, 0x88, 0xe6, 0x17, 0x06, 0x02, 0x57, 0xff, 0xf9);
DEFINE_GUID(A_SHARED, 0x1cb378e9, 0xb279, 0x41d4, 0xaf, 0x97, 0x34, 0xa2, 0x43, 0xe6, 0x83, 0x20);
DEFINE_GUID(A_SOURCE_TYPES, 0x17145fd1, 0x1b2b, 0x423c, 0x80, 0x01, 0x2b, 0x68, 0x33, 0xed, 0x35, 0x88);
DEFINE_GUID(A_ASSOCIATED, 0xf0273718, 0x4a4d, 0x4ac5, 0xa1, 0x5d, 0x30, 0x5e, 0xb5, 0xe9, 0x06, 0x67);
DEFINE_GUID(A_PROFILES, 0x36ebdc44, 0xb12c, 0x441b, 0x89, 0xf4, 0x08, 0xb2, 0xf4, 0x1a, 0x9c, 0xfc);
DEFINE_GUID(A_CLSID, 0x6821c42b, 0x65a4, 0x4e82, 0x99, 0xbc, 0x9a, 0x88, 0x20, 0x5e, 0xcd, 0x0c);
DEFINE_GUID(A_CLIENT_PID, 0x5f8d322e, 0x0fe4, 0x43e4, 0x9e, 0x50, 0xd8, 0x3e, 0xcd, 0x9f, 0xc2, 0xb8);
DEFINE_GUID(A_TOKEN, 0x8294da66, 0xf328, 0x4805, 0xb5, 0x51, 0x00, 0xde, 0xb4, 0xc5, 0x7a, 0x61);
DEFINE_GUID(PIN_CAPTURE, 0xfb6c4281, 0x0353, 0x11d1, 0x90, 0x5f, 0x00, 0x00, 0xc0, 0xcc, 0x16, 0xba);
DEFINE_GUID(PROFILE_LEGACY, 0xb4894d81, 0x62b7, 0x4eec, 0x87, 0x40, 0x80, 0x65, 0x8c, 0x4a, 0x9d, 0x3e);
DEFINE_GUID(PROFILE_FAST, 0x566e6113, 0x8c35, 0x48e7, 0xb8, 0x9f, 0xd2, 0x3f, 0xdc, 0x12, 0x19, 0xdc);

static const GUID NIL; // zeros
static LONG alive;     // objects that still exist

// ---- telling Perch ----

static HANDLE dial(const WCHAR *to, DWORD access, DWORD flags) {
	return CreateFileW(to, access, 0, NULL, OPEN_EXISTING, flags | SECURITY_SQOS_PRESENT | SECURITY_IDENTIFICATION, NULL);
}

static char host[40]; // the program this runs in: Windows' camera service, or an app

// say puts a line into Perch's log. Without Perch it goes nowhere.
static void say(const char *form, ...) {
	char s[400];
	DWORD n;
	va_list v;
	HANDLE p = dial(LOG, GENERIC_WRITE, 0);
	if (p == INVALID_HANDLE_VALUE) return;
	snprintf(s, 60, "%s %lu: ", host, (unsigned long)GetCurrentProcessId());
	n = (DWORD)strlen(s);
	va_start(v, form);
	vsnprintf(s + n, sizeof s - n - 2, form, v);
	va_end(v);
	strcat(s, "\n");
	WriteFile(p, s, (DWORD)strlen(s), &n, NULL);
	CloseHandle(p);
}

// refused notes the first few interfaces that somebody asks for and that aren't here.
static HRESULT refused(const char *what, REFIID id) {
	static LONG said;
	if (InterlockedIncrement(&said) <= 24)
		say("%s has no {%08lx-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x}", what, id->Data1, id->Data2, id->Data3, id->Data4[0], id->Data4[1], id->Data4[2], id->Data4[3],
			id->Data4[4], id->Data4[5], id->Data4[6], id->Data4[7]);
	return E_NOINTERFACE;
}

static HRESULT told(HRESULT hr, const char *what) {
	if (FAILED(hr)) say("%s: %08lx", what, (unsigned long)hr);
	return hr;
}

// ---- interfaces that mingw doesn't have ----

typedef struct Source Source;
typedef struct Stream Stream;

typedef struct {
	IMFMediaStreamVtbl base;
	HRESULT(STDMETHODCALLTYPE *SetStreamState)(IMFMediaStream *, DWORD);
	HRESULT(STDMETHODCALLTYPE *GetStreamState)(IMFMediaStream *, DWORD *);
} Stream2Vtbl;

typedef struct ControlVtbl {
	HRESULT(STDMETHODCALLTYPE *QueryInterface)(void *, REFIID, void **);
	ULONG(STDMETHODCALLTYPE *AddRef)(void *);
	ULONG(STDMETHODCALLTYPE *Release)(void *);
	HRESULT(STDMETHODCALLTYPE *SetDefaultAllocator)(void *, DWORD, IUnknown *);
	HRESULT(STDMETHODCALLTYPE *GetAllocatorUsage)(void *, DWORD, DWORD *, DWORD *);
} ControlVtbl;

typedef struct KsVtbl {
	HRESULT(STDMETHODCALLTYPE *QueryInterface)(void *, REFIID, void **);
	ULONG(STDMETHODCALLTYPE *AddRef)(void *);
	ULONG(STDMETHODCALLTYPE *Release)(void *);
	HRESULT(STDMETHODCALLTYPE *Property)(void *, void *, ULONG, void *, ULONG, ULONG *);
	HRESULT(STDMETHODCALLTYPE *Method)(void *, void *, ULONG, void *, ULONG, ULONG *);
	HRESULT(STDMETHODCALLTYPE *Event)(void *, void *, ULONG, void *, ULONG, ULONG *);
} KsVtbl;

typedef struct ServiceVtbl {
	HRESULT(STDMETHODCALLTYPE *QueryInterface)(void *, REFIID, void **);
	ULONG(STDMETHODCALLTYPE *AddRef)(void *);
	ULONG(STDMETHODCALLTYPE *Release)(void *);
	HRESULT(STDMETHODCALLTYPE *GetService)(void *, REFGUID, REFIID, void **);
} ServiceVtbl;

typedef struct { const void *v; void *of; } Part; // a further interface of an object

static HRESULT STDMETHODCALLTYPE no_ks(void *t, void *p, ULONG n, void *d, ULONG m, ULONG *got) {
	(void)t, (void)p, (void)n, (void)d, (void)m;
	if (!got) return E_POINTER;
	*got = 0;
	return HRESULT_FROM_WIN32(ERROR_SET_NOT_FOUND);
}

// ---- the stream of pictures ----

enum { STOPPED, PAUSED, RUNNING };

struct Stream {
	IMFMediaStream i;
	Part ks;
	LONG refs;
	CRITICAL_SECTION lock;
	Source *source;
	IMFMediaEventQueue *queue;
	IMFStreamDescriptor *about;
	IMFAttributes *marks;
	IMFVideoSampleAllocator *allocator;
	DWORD state;
	GUID kind;
	IUnknown **asked; // a token for each picture that Windows waits for
	int asks, room;
	HANDLE stop, wake, lines[2];
	BYTE *now, *next; // the newest picture, and the one that comes in
	BOOL fresh;
	UINT32 client;
};

static ULONG source_ref(Source *s);
static ULONG source_unref(Source *s);
static IMFMediaSource *source_of(Source *s);

static HRESULT stream_query(Stream *s, REFIID id, void **out) {
	if (!out) return E_POINTER;
	*out = NULL;
	if (IsEqualIID(id, &IID_IUnknown) || IsEqualIID(id, &IID_IMFMediaEventGenerator) || IsEqualIID(id, &IID_IMFMediaStream) || IsEqualIID(id, &IID_Stream2)) *out = &s->i;
	else if (IsEqualIID(id, &IID_Ks)) *out = &s->ks;
	else return refused("the stream", id);
	InterlockedIncrement(&s->refs);
	return S_OK;
}

static ULONG stream_unref(Stream *s) {
	LONG n = InterlockedDecrement(&s->refs);
	if (n) return n;
	if (s->about) IMFStreamDescriptor_Release(s->about);
	if (s->marks) IMFAttributes_Release(s->marks);
	if (s->allocator) IMFVideoSampleAllocator_Release(s->allocator);
	if (s->queue) IMFMediaEventQueue_Release(s->queue);
	CloseHandle(s->stop), CloseHandle(s->wake);
	DeleteCriticalSection(&s->lock);
	free(s->asked), free(s->now), free(s->next), free(s);
	InterlockedDecrement(&alive);
	return 0;
}

static void blank(BYTE *p) { memset(p, 28, W * H), memset(p + W * H, 128, W * H / 2); }

// transfer reads or writes all of it, unless the stream stops.
static BOOL transfer(Stream *s, HANDLE p, HANDLE done, BOOL out, void *data, DWORD n) {
	BYTE *b = data;
	while (n) {
		OVERLAPPED o = {.hEvent = done};
		HANDLE both[2] = {s->stop, done};
		DWORD some = 0;
		BOOL ok = out ? WriteFile(p, b, n, NULL, &o) : ReadFile(p, b, n, NULL, &o);
		if (!ok && GetLastError() != ERROR_IO_PENDING) return FALSE;
		if (WaitForMultipleObjects(2, both, FALSE, INFINITE) != WAIT_OBJECT_0 + 1) {
			CancelIoEx(p, &o);
			GetOverlappedResult(p, &o, &some, TRUE);
			return FALSE;
		}
		if (!GetOverlappedResult(p, &o, &some, FALSE) || !some) return FALSE;
		b += some, n -= some;
	}
	return TRUE;
}

// fetch takes the pictures from Perch as long as the camera runs.
static DWORD WINAPI fetch(void *arg) {
	Stream *s = arg;
	HANDLE done = CreateEventW(NULL, TRUE, FALSE, NULL);
	do {
		char hello[80];
		HANDLE p = dial(PIPE, GENERIC_READ | GENERIC_WRITE, FILE_FLAG_OVERLAPPED);
		if (p == INVALID_HANDLE_VALUE) continue;
		snprintf(hello, sizeof hello, "V %u %c%c%c%c\n", s->client, (char)s->kind.Data1, (char)(s->kind.Data1 >> 8), (char)(s->kind.Data1 >> 16), (char)(s->kind.Data1 >> 24));
		if (s->kind.Data1 < 256) snprintf(hello, sizeof hello, "V %u RGB%lu\n", s->client, s->kind.Data1);
		if (transfer(s, p, done, TRUE, hello, (DWORD)strlen(hello))) {
			for (;;) {
				DWORD head[4];
				if (!transfer(s, p, done, FALSE, head, sizeof head) || head[0] != 0x31464350 || head[1] != W || head[2] != H || head[3] != FRAME) break; // PCF1
				if (!transfer(s, p, done, FALSE, s->next, FRAME)) break;
				EnterCriticalSection(&s->lock);
				BYTE *t = s->now;
				s->now = s->next, s->next = t, s->fresh = TRUE;
				LeaveCriticalSection(&s->lock);
				SetEvent(s->wake);
			}
		}
		CloseHandle(p);
		EnterCriticalSection(&s->lock);
		blank(s->now);
		LeaveCriticalSection(&s->lock);
	} while (WaitForSingleObject(s->stop, 500) == WAIT_TIMEOUT);
	CloseHandle(done);
	return 0;
}

static BYTE clamp(int v) { return v < 0 ? 0 : v > 255 ? 255 : (BYTE)v; }

static void draw(const BYTE *in, const GUID *kind, BYTE *out, LONG pitch) {
	const BYTE *uv = in + W * H;
	if (IsEqualGUID(kind, &MFVideoFormat_NV12)) {
		for (int y = 0; y < H * 3 / 2; y++) memcpy(out + (LONG_PTR)y * pitch, in + y * W, W);
		return;
	}
	if (IsEqualGUID(kind, &MFVideoFormat_YUY2)) {
		for (int y = 0; y < H; y++) {
			const BYTE *l = in + y * W, *c = uv + y / 2 * W;
			BYTE *o = out + (LONG_PTR)y * pitch;
			for (int x = 0; x < W; x += 2, o += 4) o[0] = l[x], o[1] = c[x], o[2] = l[x + 1], o[3] = c[x + 1];
		}
		return;
	}
	for (int y = 0; y < H; y++) { // RGB32
		const BYTE *l = in + y * W, *c = uv + y / 2 * W;
		BYTE *o = out + (LONG_PTR)y * pitch;
		for (int x = 0; x < W; x++, o += 4) {
			int g = 298 * (l[x] - 16) + 128, u = c[x & ~1] - 128, v = c[x | 1] - 128;
			o[0] = clamp((g + 541 * u) >> 8), o[1] = clamp((g - 55 * u - 136 * v) >> 8), o[2] = clamp((g + 459 * v) >> 8), o[3] = 255;
		}
	}
}

static LONG size_of(const GUID *kind) { return IsEqualGUID(kind, &MFVideoFormat_NV12) ? FRAME : IsEqualGUID(kind, &MFVideoFormat_YUY2) ? W * H * 2 : W * H * 4; }
static LONG pitch_of(const GUID *kind) { return IsEqualGUID(kind, &MFVideoFormat_NV12) ? W : IsEqualGUID(kind, &MFVideoFormat_YUY2) ? W * 2 : W * 4; }

// picture makes a sample of the newest picture. The lock is held.
static HRESULT picture(Stream *s, IMFSample **out) {
	IMFMediaBuffer *b = NULL;
	IMF2DBuffer *flat = NULL;
	IMFSample *m = NULL;
	BYTE *to;
	LONG pitch;
	HRESULT hr;
	if (s->allocator) hr = IMFVideoSampleAllocator_AllocateSample(s->allocator, &m);
	else if (SUCCEEDED(hr = MFCreateSample(&m)) && SUCCEEDED(hr = MFCreateMemoryBuffer(size_of(&s->kind), &b))) {
		hr = IMFSample_AddBuffer(m, b);
		IMFMediaBuffer_Release(b), b = NULL;
	}
	if (FAILED(hr)) goto end;
	if (FAILED(hr = IMFSample_GetBufferByIndex(m, 0, &b))) goto end;
	if (SUCCEEDED(IMFMediaBuffer_QueryInterface(b, &IID_IMF2DBuffer, (void **)&flat))) {
		DWORD n;
		if (FAILED(hr = IMF2DBuffer_Lock2D(flat, &to, &pitch))) goto end;
		draw(s->now, &s->kind, to, pitch);
		IMF2DBuffer_Unlock2D(flat);
		if (SUCCEEDED(IMF2DBuffer_GetContiguousLength(flat, &n))) IMFMediaBuffer_SetCurrentLength(b, n);
	} else {
		DWORD room = 0;
		if (FAILED(hr = IMFMediaBuffer_Lock(b, &to, &room, NULL))) goto end;
		if ((LONG)room >= size_of(&s->kind)) draw(s->now, &s->kind, to, pitch_of(&s->kind));
		IMFMediaBuffer_Unlock(b);
		IMFMediaBuffer_SetCurrentLength(b, size_of(&s->kind));
	}
	IMFSample_SetSampleTime(m, MFGetSystemTime());
	IMFSample_SetSampleDuration(m, 333333);
end:
	if (flat) IMF2DBuffer_Release(flat);
	if (b) IMFMediaBuffer_Release(b);
	if (FAILED(hr) && m) IMFSample_Release(m), m = NULL;
	*out = m;
	return hr;
}

// give answers one request for each new picture, and a few times in a second when none comes.
static DWORD WINAPI give(void *arg) {
	Stream *s = arg;
	HANDLE both[2] = {s->stop, s->wake};
	ULONGLONG last = 0;
	BOOL bad = FALSE;
	DWORD given = 0;
	while (WaitForMultipleObjects(2, both, FALSE, 50) != WAIT_OBJECT_0) {
		EnterCriticalSection(&s->lock);
		if (s->asks && s->queue && s->state == RUNNING && (s->fresh || GetTickCount64() - last > 190)) {
			IMFSample *m;
			HRESULT hr = picture(s, &m);
			if (SUCCEEDED(hr)) {
				IUnknown *token = s->asked[0];
				memmove(s->asked, s->asked + 1, --s->asks * sizeof *s->asked);
				if (token) IMFSample_SetUnknown(m, &A_TOKEN, token), IUnknown_Release(token);
				hr = IMFMediaEventQueue_QueueEventParamUnk(s->queue, MEMediaSample, &NIL, S_OK, (IUnknown *)m);
				IMFSample_Release(m);
				s->fresh = FALSE, last = GetTickCount64();
				given++;
			}
			if (FAILED(hr) && !bad) bad = TRUE, told(hr, "a picture");
		}
		LeaveCriticalSection(&s->lock);
	}
	say("stop, after %lu pictures", (unsigned long)given);
	return 0;
}

static HRESULT stream_start(Stream *s, IMFMediaType *type) {
	HRESULT hr = S_OK;
	EnterCriticalSection(&s->lock);
	if (!s->queue) hr = MF_E_SHUTDOWN;
	else if (s->state == STOPPED) {
		if (type) IMFMediaType_GetGUID(type, &MF_MT_SUBTYPE, &s->kind);
		if (s->allocator && type) hr = told(IMFVideoSampleAllocator_InitializeSampleAllocator(s->allocator, 10, type), "the allocator");
		if (SUCCEEDED(hr)) {
			ResetEvent(s->stop);
			blank(s->now);
			s->fresh = FALSE;
			s->lines[0] = CreateThread(NULL, 0, fetch, s, 0, NULL);
			s->lines[1] = CreateThread(NULL, 0, give, s, 0, NULL);
			s->state = RUNNING;
			hr = IMFMediaEventQueue_QueueEventParamVar(s->queue, MEStreamStarted, &NIL, S_OK, NULL);
		}
	} else s->state = RUNNING;
	LeaveCriticalSection(&s->lock);
	return hr;
}

static HRESULT stream_stop(Stream *s) {
	HANDLE lines[2];
	BOOL was;
	EnterCriticalSection(&s->lock);
	was = s->state != STOPPED;
	s->state = STOPPED;
	memcpy(lines, s->lines, sizeof lines);
	memset(s->lines, 0, sizeof lines);
	LeaveCriticalSection(&s->lock);
	if (!was) return S_OK;
	SetEvent(s->stop);
	for (int i = 0; i < 2; i++)
		if (lines[i]) WaitForSingleObject(lines[i], 3000), CloseHandle(lines[i]);
	EnterCriticalSection(&s->lock);
	for (int i = 0; i < s->asks; i++)
		if (s->asked[i]) IUnknown_Release(s->asked[i]);
	s->asks = 0;
	if (s->allocator) IMFVideoSampleAllocator_UninitializeSampleAllocator(s->allocator);
	if (s->queue) IMFMediaEventQueue_QueueEventParamVar(s->queue, MEStreamStopped, &NIL, S_OK, NULL);
	LeaveCriticalSection(&s->lock);
	return S_OK;
}

static void stream_shutdown(Stream *s) {
	Source *source;
	stream_stop(s);
	EnterCriticalSection(&s->lock);
	if (s->queue) IMFMediaEventQueue_Shutdown(s->queue), IMFMediaEventQueue_Release(s->queue), s->queue = NULL;
	source = s->source, s->source = NULL;
	LeaveCriticalSection(&s->lock);
	(void)source; // the source holds the stream and not the other way round
}

#define STREAM(p) ((Stream *)(p))
static HRESULT STDMETHODCALLTYPE st_query(IMFMediaStream *t, REFIID id, void **out) { return stream_query(STREAM(t), id, out); }
static ULONG STDMETHODCALLTYPE st_ref(IMFMediaStream *t) { return InterlockedIncrement(&STREAM(t)->refs); }
static ULONG STDMETHODCALLTYPE st_unref(IMFMediaStream *t) { return stream_unref(STREAM(t)); }

// The event queue is thread-safe itself. It is only kept from going away.
static IMFMediaEventQueue *hold(CRITICAL_SECTION *lock, IMFMediaEventQueue **q) {
	EnterCriticalSection(lock);
	IMFMediaEventQueue *it = *q;
	if (it) IMFMediaEventQueue_AddRef(it);
	LeaveCriticalSection(lock);
	return it;
}
#define EVENTS(name, type, T) \
	static HRESULT STDMETHODCALLTYPE name##_get(type *t, DWORD flags, IMFMediaEvent **e) { \
		IMFMediaEventQueue *q = hold(&T(t)->lock, &T(t)->queue); \
		if (!q) return MF_E_SHUTDOWN; \
		HRESULT hr = IMFMediaEventQueue_GetEvent(q, flags, e); \
		IMFMediaEventQueue_Release(q); \
		return hr; \
	} \
	static HRESULT STDMETHODCALLTYPE name##_begin(type *t, IMFAsyncCallback *c, IUnknown *with) { \
		IMFMediaEventQueue *q = hold(&T(t)->lock, &T(t)->queue); \
		if (!q) return MF_E_SHUTDOWN; \
		HRESULT hr = IMFMediaEventQueue_BeginGetEvent(q, c, with); \
		IMFMediaEventQueue_Release(q); \
		return hr; \
	} \
	static HRESULT STDMETHODCALLTYPE name##_end(type *t, IMFAsyncResult *r, IMFMediaEvent **e) { \
		IMFMediaEventQueue *q = hold(&T(t)->lock, &T(t)->queue); \
		if (!q) return MF_E_SHUTDOWN; \
		HRESULT hr = IMFMediaEventQueue_EndGetEvent(q, r, e); \
		IMFMediaEventQueue_Release(q); \
		return hr; \
	} \
	static HRESULT STDMETHODCALLTYPE name##_queue(type *t, MediaEventType what, REFGUID more, HRESULT how, const PROPVARIANT *v) { \
		IMFMediaEventQueue *q = hold(&T(t)->lock, &T(t)->queue); \
		if (!q) return MF_E_SHUTDOWN; \
		HRESULT hr = IMFMediaEventQueue_QueueEventParamVar(q, what, more, how, v); \
		IMFMediaEventQueue_Release(q); \
		return hr; \
	}
EVENTS(st, IMFMediaStream, STREAM)

static HRESULT STDMETHODCALLTYPE st_source(IMFMediaStream *t, IMFMediaSource **out) {
	Stream *s = STREAM(t);
	HRESULT hr = S_OK;
	if (!out) return E_POINTER;
	EnterCriticalSection(&s->lock);
	if (s->source) source_ref(s->source), *out = source_of(s->source);
	else *out = NULL, hr = MF_E_SHUTDOWN;
	LeaveCriticalSection(&s->lock);
	return hr;
}

static HRESULT STDMETHODCALLTYPE st_about(IMFMediaStream *t, IMFStreamDescriptor **out) {
	Stream *s = STREAM(t);
	if (!out) return E_POINTER;
	*out = NULL;
	if (!s->queue) return MF_E_SHUTDOWN;
	*out = s->about;
	IMFStreamDescriptor_AddRef(s->about);
	return S_OK;
}

static HRESULT STDMETHODCALLTYPE st_ask(IMFMediaStream *t, IUnknown *token) {
	Stream *s = STREAM(t);
	HRESULT hr = S_OK;
	EnterCriticalSection(&s->lock);
	if (!s->queue) hr = MF_E_SHUTDOWN;
	else { // also a moment before it runs, when Windows has just heard of the stream
		if (s->asks == s->room) {
			IUnknown **more = realloc(s->asked, (s->room + 16) * sizeof *more);
			if (more) s->asked = more, s->room += 16;
			else hr = E_OUTOFMEMORY;
		}
		if (SUCCEEDED(hr)) {
			if (token) IUnknown_AddRef(token);
			s->asked[s->asks++] = token;
		}
	}
	LeaveCriticalSection(&s->lock);
	SetEvent(s->wake);
	return hr;
}

static HRESULT STDMETHODCALLTYPE st_set(IMFMediaStream *t, DWORD to) {
	Stream *s = STREAM(t);
	if (to == s->state) return S_OK;
	if (to == PAUSED && s->state == RUNNING) return s->state = PAUSED, S_OK;
	if (to == RUNNING) return stream_start(s, NULL);
	if (to == STOPPED) return stream_stop(s);
	return MF_E_INVALID_STATE_TRANSITION;
}
static HRESULT STDMETHODCALLTYPE st_state(IMFMediaStream *t, DWORD *out) {
	if (!out) return E_POINTER;
	*out = STREAM(t)->state;
	return S_OK;
}

static const Stream2Vtbl stream_v = {
	{st_query, st_ref, st_unref, st_get, st_begin, st_end, st_queue, st_source, st_about, st_ask}, st_set, st_state};

static HRESULT STDMETHODCALLTYPE sk_query(void *t, REFIID id, void **out) { return stream_query(((Part *)t)->of, id, out); }
static ULONG STDMETHODCALLTYPE sk_ref(void *t) { return InterlockedIncrement(&STREAM(((Part *)t)->of)->refs); }
static ULONG STDMETHODCALLTYPE sk_unref(void *t) { return stream_unref(((Part *)t)->of); }
static const KsVtbl stream_ks = {sk_query, sk_ref, sk_unref, no_ks, no_ks, no_ks};

static HRESULT media_type(const GUID *kind, IMFMediaType **out) {
	IMFMediaType *t;
	HRESULT hr = MFCreateMediaType(&t);
	if (FAILED(hr)) return hr;
	IMFMediaType_SetGUID(t, &MF_MT_MAJOR_TYPE, &MFMediaType_Video);
	IMFMediaType_SetGUID(t, &MF_MT_SUBTYPE, kind);
	IMFMediaType_SetUINT64(t, &MF_MT_FRAME_SIZE, (UINT64)W << 32 | H);
	IMFMediaType_SetUINT64(t, &MF_MT_FRAME_RATE, (UINT64)30 << 32 | 1);
	IMFMediaType_SetUINT64(t, &MF_MT_PIXEL_ASPECT_RATIO, (UINT64)1 << 32 | 1);
	IMFMediaType_SetUINT32(t, &MF_MT_INTERLACE_MODE, MFVideoInterlace_Progressive);
	IMFMediaType_SetUINT32(t, &MF_MT_ALL_SAMPLES_INDEPENDENT, TRUE);
	IMFMediaType_SetUINT32(t, &MF_MT_FIXED_SIZE_SAMPLES, TRUE);
	IMFMediaType_SetUINT32(t, &MF_MT_SAMPLE_SIZE, size_of(kind));
	IMFMediaType_SetUINT32(t, &MF_MT_DEFAULT_STRIDE, pitch_of(kind));
	IMFMediaType_SetUINT32(t, &MF_MT_AVG_BITRATE, size_of(kind) * 8 * 30);
	*out = t;
	return S_OK;
}

static HRESULT new_stream(Source *source, UINT32 client, Stream **out) {
	const GUID *kinds[3] = {&MFVideoFormat_NV12, &MFVideoFormat_YUY2, &MFVideoFormat_RGB32};
	IMFMediaType *types[3] = {0};
	IMFMediaTypeHandler *handler = NULL;
	Stream *s = calloc(1, sizeof *s);
	HRESULT hr;
	if (!s) return E_OUTOFMEMORY;
	InterlockedIncrement(&alive);
	s->i.lpVtbl = (IMFMediaStreamVtbl *)&stream_v.base;
	s->ks.v = &stream_ks, s->ks.of = s;
	s->refs = 1, s->source = source, s->client = client;
	s->kind = MFVideoFormat_NV12;
	InitializeCriticalSection(&s->lock);
	s->stop = CreateEventW(NULL, TRUE, FALSE, NULL);
	s->wake = CreateEventW(NULL, FALSE, FALSE, NULL);
	s->now = malloc(FRAME), s->next = malloc(FRAME);
	hr = s->now && s->next ? S_OK : E_OUTOFMEMORY;
	for (int i = 0; i < 3 && SUCCEEDED(hr); i++) hr = media_type(kinds[i], &types[i]);
	if (SUCCEEDED(hr)) hr = MFCreateStreamDescriptor(0, 3, types, &s->about);
	if (SUCCEEDED(hr)) hr = IMFStreamDescriptor_GetMediaTypeHandler(s->about, &handler);
	if (SUCCEEDED(hr)) hr = IMFMediaTypeHandler_SetCurrentMediaType(handler, types[0]);
	if (SUCCEEDED(hr)) hr = MFCreateAttributes(&s->marks, 4);
	for (int i = 0; i < 2 && SUCCEEDED(hr); i++) {
		IMFAttributes *a = i ? (IMFAttributes *)s->about : s->marks;
		IMFAttributes_SetGUID(a, &A_STREAM_CATEGORY, &PIN_CAPTURE);
		IMFAttributes_SetUINT32(a, &A_STREAM_ID, 0);
		IMFAttributes_SetUINT32(a, &A_SHARED, 1);
		IMFAttributes_SetUINT32(a, &A_SOURCE_TYPES, 1); // color
	}
	if (SUCCEEDED(hr)) hr = MFCreateEventQueue(&s->queue);
	if (handler) IMFMediaTypeHandler_Release(handler);
	for (int i = 0; i < 3; i++)
		if (types[i]) IMFMediaType_Release(types[i]);
	if (FAILED(hr)) stream_unref(s), s = NULL;
	*out = s;
	return hr;
}

// ---- the camera ----

struct Source {
	IMFMediaSourceEx i;
	Part service, ks, control;
	LONG refs;
	CRITICAL_SECTION lock;
	IMFMediaEventQueue *queue;
	IMFPresentationDescriptor *about;
	IMFAttributes *marks;
	Stream *stream;
	BOOL shown; // the stream has been announced before
};

#define SOURCE(p) ((Source *)(p))
static ULONG source_ref(Source *s) { return InterlockedIncrement(&s->refs); }
static IMFMediaSource *source_of(Source *s) { return (IMFMediaSource *)&s->i; }

static ULONG source_unref(Source *s) {
	LONG n = InterlockedDecrement(&s->refs);
	if (n) return n;
	if (s->stream) stream_shutdown(s->stream), stream_unref(s->stream);
	if (s->queue) IMFMediaEventQueue_Shutdown(s->queue), IMFMediaEventQueue_Release(s->queue);
	if (s->about) IMFPresentationDescriptor_Release(s->about);
	if (s->marks) IMFAttributes_Release(s->marks);
	DeleteCriticalSection(&s->lock);
	free(s);
	InterlockedDecrement(&alive);
	return 0;
}

static HRESULT source_query(Source *s, REFIID id, void **out) {
	if (!out) return E_POINTER;
	*out = NULL;
	if (IsEqualIID(id, &IID_IUnknown) || IsEqualIID(id, &IID_IMFMediaEventGenerator) || IsEqualIID(id, &IID_IMFMediaSource) || IsEqualIID(id, &IID_IMFMediaSourceEx)) *out = &s->i;
	else if (IsEqualIID(id, &IID_IMFGetService)) *out = &s->service;
	else if (IsEqualIID(id, &IID_Ks)) *out = &s->ks;
	else if (IsEqualIID(id, &IID_AllocatorControl)) *out = &s->control;
	else return refused("the camera", id);
	source_ref(s);
	return S_OK;
}

static HRESULT STDMETHODCALLTYPE so_query(IMFMediaSourceEx *t, REFIID id, void **out) { return source_query(SOURCE(t), id, out); }
static ULONG STDMETHODCALLTYPE so_ref(IMFMediaSourceEx *t) { return source_ref(SOURCE(t)); }
static ULONG STDMETHODCALLTYPE so_unref(IMFMediaSourceEx *t) { return source_unref(SOURCE(t)); }
EVENTS(so, IMFMediaSourceEx, SOURCE)

static HRESULT STDMETHODCALLTYPE so_character(IMFMediaSourceEx *t, DWORD *out) {
	if (!out) return E_POINTER;
	*out = MFMEDIASOURCE_IS_LIVE;
	return SOURCE(t)->queue ? S_OK : MF_E_SHUTDOWN;
}

static HRESULT STDMETHODCALLTYPE so_about(IMFMediaSourceEx *t, IMFPresentationDescriptor **out) {
	Source *s = SOURCE(t);
	HRESULT hr;
	if (!out) return E_POINTER;
	*out = NULL;
	EnterCriticalSection(&s->lock);
	hr = s->queue ? IMFPresentationDescriptor_Clone(s->about, out) : MF_E_SHUTDOWN;
	LeaveCriticalSection(&s->lock);
	return hr;
}

static HRESULT STDMETHODCALLTYPE so_start(IMFMediaSourceEx *t, IMFPresentationDescriptor *with, const GUID *form, const PROPVARIANT *at) {
	Source *s = SOURCE(t);
	IMFStreamDescriptor *d = NULL;
	IMFMediaTypeHandler *handler = NULL;
	IMFMediaType *type = NULL;
	PROPVARIANT now;
	BOOL wanted = FALSE;
	DWORD n = 0;
	HRESULT hr;
	if (!with || !at) return E_POINTER;
	if (form && !IsEqualGUID(form, &NIL)) return MF_E_UNSUPPORTED_TIME_FORMAT;
	EnterCriticalSection(&s->lock);
	if (!s->queue) hr = MF_E_SHUTDOWN;
	else if (SUCCEEDED(hr = IMFPresentationDescriptor_GetStreamDescriptorCount(with, &n)) && n != 1) hr = E_INVALIDARG;
	if (SUCCEEDED(hr)) hr = IMFPresentationDescriptor_GetStreamDescriptorByIndex(with, 0, &wanted, &d);
	if (SUCCEEDED(hr) && wanted) {
		IMFPresentationDescriptor_SelectStream(s->about, 0);
		if (SUCCEEDED(hr = IMFStreamDescriptor_GetMediaTypeHandler(d, &handler))) hr = IMFMediaTypeHandler_GetCurrentMediaType(handler, &type);
		if (SUCCEEDED(hr)) hr = IMFMediaEventQueue_QueueEventParamUnk(s->queue, s->shown ? MEUpdatedStream : MENewStream, &NIL, S_OK, (IUnknown *)&s->stream->i);
		s->shown = TRUE;
		if (SUCCEEDED(hr) && s->stream->state != STOPPED) stream_stop(s->stream); // perhaps with another format
		if (SUCCEEDED(hr)) hr = stream_start(s->stream, type);
	} else if (SUCCEEDED(hr)) {
		IMFPresentationDescriptor_DeselectStream(s->about, 0);
		stream_stop(s->stream);
	}
	if (SUCCEEDED(hr)) {
		PropVariantInit(&now);
		now.vt = VT_I8, now.hVal.QuadPart = MFGetSystemTime();
		hr = IMFMediaEventQueue_QueueEventParamVar(s->queue, MESourceStarted, &NIL, S_OK, &now);
	}
	LeaveCriticalSection(&s->lock);
	if (type) IMFMediaType_Release(type);
	if (handler) IMFMediaTypeHandler_Release(handler);
	if (d) IMFStreamDescriptor_Release(d);
	say("start: %08lx, wanted %d, samples from %s", (unsigned long)hr, wanted, s->stream->allocator ? "Windows" : "here");
	return hr;
}

static HRESULT STDMETHODCALLTYPE so_stop(IMFMediaSourceEx *t) {
	Source *s = SOURCE(t);
	HRESULT hr = MF_E_SHUTDOWN;
	EnterCriticalSection(&s->lock);
	if (s->queue) {
		stream_stop(s->stream);
		IMFPresentationDescriptor_DeselectStream(s->about, 0);
		hr = IMFMediaEventQueue_QueueEventParamVar(s->queue, MESourceStopped, &NIL, S_OK, NULL);
	}
	LeaveCriticalSection(&s->lock);
	return hr;
}

static HRESULT STDMETHODCALLTYPE so_pause(IMFMediaSourceEx *t) {
	(void)t;
	return MF_E_INVALID_STATE_TRANSITION; // live
}

static HRESULT STDMETHODCALLTYPE so_shutdown(IMFMediaSourceEx *t) {
	Source *s = SOURCE(t);
	HRESULT hr = MF_E_SHUTDOWN;
	EnterCriticalSection(&s->lock);
	if (s->queue) {
		stream_shutdown(s->stream);
		IMFMediaEventQueue_Shutdown(s->queue);
		IMFMediaEventQueue_Release(s->queue);
		s->queue = NULL;
		hr = S_OK;
	}
	LeaveCriticalSection(&s->lock);
	return hr;
}

static HRESULT STDMETHODCALLTYPE so_marks(IMFMediaSourceEx *t, IMFAttributes **out) {
	if (!out) return E_POINTER;
	*out = SOURCE(t)->marks;
	IMFAttributes_AddRef(*out);
	return S_OK;
}

static HRESULT STDMETHODCALLTYPE so_stream_marks(IMFMediaSourceEx *t, DWORD id, IMFAttributes **out) {
	if (!out) return E_POINTER;
	*out = NULL;
	if (id) return MF_E_INVALIDSTREAMNUMBER;
	*out = SOURCE(t)->stream->marks;
	IMFAttributes_AddRef(*out);
	return S_OK;
}

static HRESULT STDMETHODCALLTYPE so_3d(IMFMediaSourceEx *t, IUnknown *manager) {
	(void)t, (void)manager;
	return S_OK; // the pictures come from the processor anyway
}

static const IMFMediaSourceExVtbl source_v = {so_query, so_ref, so_unref, so_get, so_begin, so_end, so_queue, so_character, so_about, so_start,
	so_stop, so_pause, so_shutdown, so_marks, so_stream_marks, so_3d};

static HRESULT STDMETHODCALLTYPE sp_query(void *t, REFIID id, void **out) { return source_query(((Part *)t)->of, id, out); }
static ULONG STDMETHODCALLTYPE sp_ref(void *t) { return source_ref(((Part *)t)->of); }
static ULONG STDMETHODCALLTYPE sp_unref(void *t) { return source_unref(((Part *)t)->of); }

static HRESULT STDMETHODCALLTYPE no_service(void *t, REFGUID what, REFIID id, void **out) {
	(void)t, (void)what, (void)id;
	if (out) *out = NULL;
	return MF_E_UNSUPPORTED_SERVICE;
}

static HRESULT STDMETHODCALLTYPE co_set(void *t, DWORD id, IUnknown *a) {
	Stream *s = SOURCE(((Part *)t)->of)->stream;
	IMFVideoSampleAllocator *it;
	HRESULT hr;
	if (!a) return E_POINTER;
	if (id) return MF_E_INVALIDSTREAMNUMBER;
	if (FAILED(hr = told(IUnknown_QueryInterface(a, &IID_IMFVideoSampleAllocator, (void **)&it), "an allocator"))) return hr;
	EnterCriticalSection(&s->lock);
	if (s->allocator) IMFVideoSampleAllocator_Release(s->allocator);
	s->allocator = it;
	LeaveCriticalSection(&s->lock);
	return S_OK;
}

static HRESULT STDMETHODCALLTYPE co_usage(void *t, DWORD id, DWORD *in, DWORD *usage) {
	(void)t;
	if (!in || !usage) return E_POINTER;
	if (id) return MF_E_INVALIDSTREAMNUMBER;
	*in = id, *usage = 0; // uses the allocator that it is given
	return S_OK;
}

static const ServiceVtbl source_service = {sp_query, sp_ref, sp_unref, no_service};
static const KsVtbl source_ks = {sp_query, sp_ref, sp_unref, no_ks, no_ks, no_ks};
static const ControlVtbl source_control = {sp_query, sp_ref, sp_unref, co_set, co_usage};

// ---- what the camera is good for ----

typedef struct Profile { const struct {
	HRESULT(STDMETHODCALLTYPE *QueryInterface)(struct Profile *, REFIID, void **);
	ULONG(STDMETHODCALLTYPE *AddRef)(struct Profile *);
	ULONG(STDMETHODCALLTYPE *Release)(struct Profile *);
	HRESULT(STDMETHODCALLTYPE *GetProfileId)(struct Profile *, void *);
	HRESULT(STDMETHODCALLTYPE *AddProfileFilter)(struct Profile *, UINT32, LPCWSTR);
} *v; } Profile;

typedef struct Profiles { const struct {
	HRESULT(STDMETHODCALLTYPE *QueryInterface)(struct Profiles *, REFIID, void **);
	ULONG(STDMETHODCALLTYPE *AddRef)(struct Profiles *);
	ULONG(STDMETHODCALLTYPE *Release)(struct Profiles *);
	DWORD(STDMETHODCALLTYPE *GetProfileCount)(struct Profiles *);
	HRESULT(STDMETHODCALLTYPE *GetProfile)(struct Profiles *, DWORD, Profile **);
	HRESULT(STDMETHODCALLTYPE *AddProfile)(struct Profiles *, Profile *);
} *v; } Profiles;

static FARPROC find(const char *name) {
	FARPROC f = NULL;
	const WCHAR *in[] = {L"mfsensorgroup.dll", L"mfplat.dll"};
	for (int i = 0; i < 2 && !f; i++) {
		HMODULE m = LoadLibraryExW(in[i], NULL, LOAD_LIBRARY_SEARCH_SYSTEM32);
		if (m) f = GetProcAddress(m, name);
	}
	return f;
}

static void profiles(IMFAttributes *to) {
	HRESULT(WINAPI *all)(Profiles **) = (void *)find("MFCreateSensorProfileCollection");
	HRESULT(WINAPI *one)(REFGUID, UINT32, LPCWSTR, Profile **) = (void *)find("MFCreateSensorProfile");
	Profiles *l = NULL;
	Profile *p = NULL;
	if (!all || !one || FAILED(all(&l))) return;
	for (int i = 0; i < 2; i++) {
		if (FAILED(one(i ? &PROFILE_FAST : &PROFILE_LEGACY, 0, NULL, &p))) continue;
		if (SUCCEEDED(p->v->AddProfileFilter(p, 0, i ? L"((RES==;FRT>=60,1;SUT==))" : L"((RES==;FRT<=30,1;SUT==))"))) l->v->AddProfile(l, p);
		p->v->Release(p);
	}
	told(IMFAttributes_SetUnknown(to, &A_PROFILES, (IUnknown *)l), "the profiles");
	l->v->Release(l);
}

static HRESULT new_source(IMFAttributes *from, Source **out) {
	Source *s = calloc(1, sizeof *s);
	UINT32 client = 0;
	HRESULT hr;
	*out = NULL;
	if (!s) return E_OUTOFMEMORY;
	InterlockedIncrement(&alive);
	s->i.lpVtbl = (IMFMediaSourceExVtbl *)&source_v;
	s->service.v = &source_service, s->ks.v = &source_ks, s->control.v = &source_control;
	s->service.of = s->ks.of = s->control.of = s;
	s->refs = 1;
	InitializeCriticalSection(&s->lock);
	IMFAttributes_GetUINT32(from, &A_CLIENT_PID, &client);
	hr = MFCreateAttributes(&s->marks, 8);
	if (SUCCEEDED(hr)) hr = IMFAttributes_CopyAllItems(from, s->marks);
	if (SUCCEEDED(hr)) profiles(s->marks), hr = new_stream(s, client, &s->stream);
	if (SUCCEEDED(hr)) hr = MFCreatePresentationDescriptor(1, &s->stream->about, &s->about);
	if (SUCCEEDED(hr)) hr = MFCreateEventQueue(&s->queue);
	if (FAILED(hr)) source_unref(s), s = NULL;
	*out = s;
	return hr;
}

// ---- how Windows gets it ----

typedef struct {
	IMFActivate i;
	LONG refs;
	IMFAttributes *a;
	CRITICAL_SECTION lock;
	Source *source;
} Activate;
#define ACT(p) ((Activate *)(p))
#define A(p) (ACT(p)->a)

static HRESULT STDMETHODCALLTYPE ac_query(IMFActivate *t, REFIID id, void **out) {
	if (!out) return E_POINTER;
	*out = NULL;
	if (!IsEqualIID(id, &IID_IUnknown) && !IsEqualIID(id, &IID_IMFAttributes) && !IsEqualIID(id, &IID_IMFActivate)) return refused("the class", id);
	*out = t;
	InterlockedIncrement(&ACT(t)->refs);
	return S_OK;
}
static ULONG STDMETHODCALLTYPE ac_ref(IMFActivate *t) { return InterlockedIncrement(&ACT(t)->refs); }
static ULONG STDMETHODCALLTYPE ac_unref(IMFActivate *t) {
	LONG n = InterlockedDecrement(&ACT(t)->refs);
	if (n) return n;
	if (ACT(t)->source) source_unref(ACT(t)->source);
	if (A(t)) IMFAttributes_Release(A(t));
	DeleteCriticalSection(&ACT(t)->lock);
	free(t);
	InterlockedDecrement(&alive);
	return 0;
}
#define F HRESULT STDMETHODCALLTYPE
static F a_get(IMFActivate *t, REFGUID k, PROPVARIANT *v) { return IMFAttributes_GetItem(A(t), k, v); }
static F a_type(IMFActivate *t, REFGUID k, MF_ATTRIBUTE_TYPE *v) { return IMFAttributes_GetItemType(A(t), k, v); }
static F a_same(IMFActivate *t, REFGUID k, REFPROPVARIANT v, WINBOOL *r) { return IMFAttributes_CompareItem(A(t), k, v, r); }
static F a_compare(IMFActivate *t, IMFAttributes *o, MF_ATTRIBUTES_MATCH_TYPE m, WINBOOL *r) { return IMFAttributes_Compare(A(t), o, m, r); }
static F a_u32(IMFActivate *t, REFGUID k, UINT32 *v) { return IMFAttributes_GetUINT32(A(t), k, v); }
static F a_u64(IMFActivate *t, REFGUID k, UINT64 *v) { return IMFAttributes_GetUINT64(A(t), k, v); }
static F a_double(IMFActivate *t, REFGUID k, double *v) { return IMFAttributes_GetDouble(A(t), k, v); }
static F a_guid(IMFActivate *t, REFGUID k, GUID *v) { return IMFAttributes_GetGUID(A(t), k, v); }
static F a_length(IMFActivate *t, REFGUID k, UINT32 *v) { return IMFAttributes_GetStringLength(A(t), k, v); }
static F a_string(IMFActivate *t, REFGUID k, LPWSTR v, UINT32 n, UINT32 *l) { return IMFAttributes_GetString(A(t), k, v, n, l); }
static F a_string2(IMFActivate *t, REFGUID k, LPWSTR *v, UINT32 *l) { return IMFAttributes_GetAllocatedString(A(t), k, v, l); }
static F a_blobsize(IMFActivate *t, REFGUID k, UINT32 *v) { return IMFAttributes_GetBlobSize(A(t), k, v); }
static F a_blob(IMFActivate *t, REFGUID k, UINT8 *v, UINT32 n, UINT32 *l) { return IMFAttributes_GetBlob(A(t), k, v, n, l); }
static F a_blob2(IMFActivate *t, REFGUID k, UINT8 **v, UINT32 *l) { return IMFAttributes_GetAllocatedBlob(A(t), k, v, l); }
static F a_unknown(IMFActivate *t, REFGUID k, REFIID i, LPVOID *v) { return IMFAttributes_GetUnknown(A(t), k, i, v); }
static F a_set(IMFActivate *t, REFGUID k, REFPROPVARIANT v) { return IMFAttributes_SetItem(A(t), k, v); }
static F a_delete(IMFActivate *t, REFGUID k) { return IMFAttributes_DeleteItem(A(t), k); }
static F a_clear(IMFActivate *t) { return IMFAttributes_DeleteAllItems(A(t)); }
static F a_su32(IMFActivate *t, REFGUID k, UINT32 v) { return IMFAttributes_SetUINT32(A(t), k, v); }
static F a_su64(IMFActivate *t, REFGUID k, UINT64 v) { return IMFAttributes_SetUINT64(A(t), k, v); }
static F a_sdouble(IMFActivate *t, REFGUID k, double v) { return IMFAttributes_SetDouble(A(t), k, v); }
static F a_sguid(IMFActivate *t, REFGUID k, REFGUID v) { return IMFAttributes_SetGUID(A(t), k, v); }
static F a_sstring(IMFActivate *t, REFGUID k, LPCWSTR v) { return IMFAttributes_SetString(A(t), k, v); }
static F a_sblob(IMFActivate *t, REFGUID k, const UINT8 *v, UINT32 n) { return IMFAttributes_SetBlob(A(t), k, v, n); }
static F a_sunknown(IMFActivate *t, REFGUID k, IUnknown *v) { return IMFAttributes_SetUnknown(A(t), k, v); }
static F a_lock(IMFActivate *t) { return IMFAttributes_LockStore(A(t)); }
static F a_unlock(IMFActivate *t) { return IMFAttributes_UnlockStore(A(t)); }
static F a_count(IMFActivate *t, UINT32 *v) { return IMFAttributes_GetCount(A(t), v); }
static F a_index(IMFActivate *t, UINT32 i, GUID *k, PROPVARIANT *v) { return IMFAttributes_GetItemByIndex(A(t), i, k, v); }
static F a_copy(IMFActivate *t, IMFAttributes *to) { return IMFAttributes_CopyAllItems(A(t), to); }

static F ac_make(IMFActivate *t, REFIID id, void **out) {
	Activate *a = ACT(t);
	HRESULT hr = S_OK;
	BOOL made = FALSE;
	if (!out) return E_POINTER;
	*out = NULL;
	EnterCriticalSection(&a->lock);
	if (a->source && !a->source->queue) source_unref(a->source), a->source = NULL; // it has been shut down
	if (!a->source) made = TRUE, hr = told(new_source(a->a, &a->source), "the camera");
	if (SUCCEEDED(hr)) hr = source_query(a->source, id, out);
	LeaveCriticalSection(&a->lock);
	say("%s for program %u: %08lx", made ? "made" : "opened again", a->source ? a->source->stream->client : 0, (unsigned long)hr);
	return hr;
}
static F ac_end(IMFActivate *t) { (void)t; return E_NOTIMPL; } // as Microsoft asks for
static F ac_forget(IMFActivate *t) {
	Activate *a = ACT(t);
	EnterCriticalSection(&a->lock);
	if (a->source) source_unref(a->source), a->source = NULL;
	LeaveCriticalSection(&a->lock);
	return E_NOTIMPL;
}

static const IMFActivateVtbl activate_v = {ac_query, ac_ref, ac_unref, a_get, a_type, a_same, a_compare, a_u32, a_u64, a_double, a_guid, a_length, a_string,
	a_string2, a_blobsize, a_blob, a_blob2, a_unknown, a_set, a_delete, a_clear, a_su32, a_su64, a_sdouble, a_sguid, a_sstring, a_sblob, a_sunknown, a_lock,
	a_unlock, a_count, a_index, a_copy, ac_make, ac_end, ac_forget};

static F f_query(IClassFactory *t, REFIID id, void **out) {
	if (!out) return E_POINTER;
	*out = IsEqualIID(id, &IID_IUnknown) || IsEqualIID(id, &IID_IClassFactory) ? t : NULL;
	return *out ? S_OK : E_NOINTERFACE;
}
static ULONG STDMETHODCALLTYPE f_ref(IClassFactory *t) { (void)t; return 2; }
static F f_make(IClassFactory *t, IUnknown *outer, REFIID id, void **out) {
	Activate *a;
	HRESULT hr;
	(void)t;
	if (!out) return E_POINTER;
	*out = NULL;
	if (outer) return CLASS_E_NOAGGREGATION;
	if (!(a = calloc(1, sizeof *a))) return E_OUTOFMEMORY;
	InterlockedIncrement(&alive);
	a->i.lpVtbl = (IMFActivateVtbl *)&activate_v;
	a->refs = 1;
	InitializeCriticalSection(&a->lock);
	hr = MFCreateAttributes(&a->a, 4);
	if (SUCCEEDED(hr)) hr = IMFAttributes_SetUINT32(a->a, &A_ASSOCIATED, 1);
	if (SUCCEEDED(hr)) hr = IMFAttributes_SetGUID(a->a, &A_CLSID, &CLSID_Perch);
	if (SUCCEEDED(hr)) hr = ac_query(&a->i, id, out);
	ac_unref(&a->i);
	return told(hr, "the class");
}
static F f_lock(IClassFactory *t, WINBOOL on) {
	(void)t;
	if (on) InterlockedIncrement(&alive);
	else InterlockedDecrement(&alive);
	return S_OK;
}
static const IClassFactoryVtbl factory_v = {f_query, f_ref, f_ref, f_make, f_lock};
static IClassFactory factory = {(IClassFactoryVtbl *)&factory_v};

__declspec(dllexport) HRESULT WINAPI DllGetClassObject(REFCLSID what, REFIID id, void **out) {
	if (!out) return E_POINTER;
	*out = NULL;
	return IsEqualCLSID(what, &CLSID_Perch) ? f_query(&factory, id, out) : CLASS_E_CLASSNOTAVAILABLE;
}

__declspec(dllexport) HRESULT WINAPI DllCanUnloadNow(void) { return alive ? S_FALSE : S_OK; }

BOOL WINAPI DllMain(HINSTANCE self, DWORD why, void *more) {
	(void)more;
	if (why == DLL_PROCESS_ATTACH) {
		char path[MAX_PATH] = "";
		char *name = path;
		DisableThreadLibraryCalls(self);
		GetModuleFileNameA(NULL, path, sizeof path - 1);
		for (char *c = path; *c; c++)
			if (*c == '\\') name = c + 1;
		snprintf(host, sizeof host, "%s", name);
	}
	return TRUE;
}
