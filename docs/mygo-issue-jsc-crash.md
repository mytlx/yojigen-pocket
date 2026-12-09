# macOS: app crashes with "Trace/BPT trap: 5" on a JavaScriptCore GC thread when JSC scans the main thread while it runs Go code

## Summary

On macOS, a MyGo app sometimes dies with `Trace/BPT trap: 5` (EXC_BREAKPOINT / SIGTRAP). The crashed thread is a JavaScriptCore GC thread: either `JSC Heap Collector Thread` or `Heap Helper Thread`. Go prints nothing, because the signal arrives on a thread Go does not own and Go re-raises it with the default action.

The more the page talks to Go, the sooner it happens. The repro below, a page that sends bursts of calls to a Go method, crashed after 110 s and 183 s in two of three runs. In a normal app it happens now and then; for us it shows up as random crashes in long end-to-end test runs.

Root cause, in short:
1. WebKit runs JavaScriptCore on the app's main thread to turn the body of every script message into an Objective-C object. MyGo's bridge posts every JS → Go message this way. `Page.Eval` results, which arrive through a completion handler, go through the same machinery.
2. That registers the main thread with JSC's conservative garbage collector.
3. When JSC later suspends the main thread to scan its stack, the main thread is often running Go code on a goroutine stack. That stack lives in the Go heap, far above the main thread's own stack.
4. JSC computes a negative stack size and asks for about 2^64 bytes. libpas panics on the failed allocation.

## Environment

- mygo v0.10.0. The code paths involved are the same in v0.11.1 and v1.0.0-beta.6.
- Go 1.27.3 darwin/arm64
- macOS 15.7.8 (24G824), Apple M1 Pro, WebKit 20621.3.11.11.3

## Reproduction

`go.mod`:

```
module repro

go 1.27.3

require github.com/egoist/mygo v0.10.0
```

`main.go`:

```go
// A page that calls a Go method in a loop crashes the app on macOS with
// "Trace/BPT trap: 5" on a JavaScriptCore GC thread.
package main

import (
	"log"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

type Echo struct{}

var calls atomic.Int64

// Len is called from the page with a few KB of text.
func (Echo) Len(s string) int {
	calls.Add(1)
	return len(s)
}

const page = `<!doctype html>
<title>mygo JSC crash repro</title>
<p id="n">…</p>
<script>
  const s = "x".repeat(4000);
  let n = 0;
  (async () => {
    for (;;) {
      // Bursts: 2000 calls at once, then wait for all of them.
      await Promise.all(Array.from({ length: 2000 }, (_, i) => mygo.call("Echo.Len", s + i)));
      n += 2000;
    }
  })();
  setInterval(() => { document.getElementById("n").textContent = n + " calls"; }, 500);
</script>`

func main() {
	mygo.Bind(Echo{})
	start := time.Now()
	go func() {
		for range time.Tick(10 * time.Second) {
			log.Printf("alive after %s, %d calls", time.Since(start).Round(time.Second), calls.Load())
		}
	}()
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{Width: 360, Height: 160})
		win.Page().LoadHTML(page, "")
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
```

Run it with `go mod tidy && go run .`. The window shows a call counter, and Go logs a line every 10 seconds.

Results on my machine:

| Run | Result |
|---|---|
| 1 | crashed after 183 s (about 7.7 M calls) |
| 2 | crashed after 110 s (about 4.2 M calls) |
| 3 | still alive when I stopped it at 300 s |

Both crash reports are the ones shown below: same thread, same address.

The bursts matter. A version that keeps a steady 32 calls in flight ran for 5 minutes (13 M calls) without crashing. My guess is that bursts make the app-process VM allocate fast enough that its collections run on the collector thread while the main thread is back in Go code.

## The crash

The crash report from the repro above, and from every crash of our own app (we've had four, all the same):

```
Exception Type:      EXC_BREAKPOINT (SIGTRAP)
Exception Codes:     0x0000000000000001, 0x00000001add0fdec   (JavaScriptCore + 0x1713dec)
Termination Reason:  Namespace SIGNAL, Code 5 Trace/BPT trap: 5
Triggered by Thread: JSC Heap Collector Thread
```

The brk is in `pas_panic_on_out_of_memory_error`. The crash report's backtrace of that thread only shows Go's handler re-raising the signal (`raise` → `pthread_kill`). The native backtrace below was captured in lldb, before Go's handler ran. It comes from our app under a similar load, built against mygo v0.10.0. This time the crash landed on a helper thread of the same collection:

```
* thread #33, name = 'Heap Helper Thread', stop reason = EXC_BREAKPOINT
  frame #0: JavaScriptCore`pas_panic_on_out_of_memory_error
  frame #1: JavaScriptCore`bmalloc_allocate_impl_impl_slow + 68
  frame #2: JavaScriptCore`bmalloc_allocate_impl_casual_case + 544
  frame #3: JavaScriptCore`JSC::growBuffer(unsigned long, void**, unsigned long*) + 68
  frame #4: JavaScriptCore`JSC::MachineThreads::gatherConservativeRoots(...) + 380
  frame #5: JavaScriptCore`JSC::Heap::addCoreConstraints()::$_1 ...
  frame #6: JavaScriptCore`JSC::MarkingConstraintSolver::runExecutionThread(...)
  frame #7: JavaScriptCore`JSC::SlotVisitor::drainFromShared(...)
  frame #8: JavaScriptCore`JSC::Heap::runBeginPhase(...)::$_1 ...
  ...
```

The main thread at that moment, which also matches the repro's crash report:

```
JSC::Heap::acquireAccessSlow()
JSC::JSLockHolder::JSLockHolder(JSC::VM&)
-[JSValue dealloc]
objc_autoreleasePoolPop
WebKit::WebUserContentControllerProxy::didPostMessage(...)
WebKit::WebUserContentControllerProxy::didReceiveMessage(...)
IPC::Connection::dispatchIncomingMessages()
...
-[NSApplication run]
```

Registers in that run:

- `growBuffer` was asked for size `0xfffff06c7812d5b0`. As a signed number that is about −1 TB.
- It then requested a capacity of `0xffffe0d8f025c000`, which is that size × 2 rounded up to a page.
- The main thread's stack origin was `0x16fe00000`, with an 8 MB stack.

So when JSC suspended the main thread, its stack pointer was about 1 TB *above* the top of the main thread's stack. That is where the Go heap is: since Go 1.26 the heap base is randomized, and in another run `vmmap` showed it at `0x177730000000`.

## Root cause

1. **WebKit runs JSC on the app's main thread.** WebKit keeps a JavaScriptCore VM in the app (UI) process and uses it on the main thread to convert JavaScript values to Objective-C objects. This covers:
   - the body of every `WKScriptMessage`. MyGo's bridge sends every call and event through `webkit.messageHandlers.mygo.postMessage(string)`;
   - the result handed to the completion handler of `callAsyncJavaScript:…completionHandler:` and `evaluateJavaScript:completionHandler:`. MyGo uses these for `Page.Eval` and `PictureInPictureActive`.

   When the main thread takes that VM's lock, JSC registers it with the VM's conservative GC (`MachineThreads`).
2. **The GC scans registered threads from other threads.** When the VM collects garbage on its collector or helper threads, it suspends every other registered thread and copies its stack, from the stack pointer up to the thread's stack origin (`captureStack` / `tryCopyOtherThreadStack` in [MachineStackMarker.cpp](https://github.com/WebKit/WebKit/blob/main/Source/JavaScriptCore/heap/MachineStackMarker.cpp)). It assumes the stack pointer is inside the thread's stack. It clamps only the low end; the only check on the high end is an ASSERT, which release builds leave out.
3. **The main thread of a MyGo app runs Go code on goroutine stacks.** Every Objective-C callback into Go runs on a goroutine stack in the Go heap, far above the main thread's stack origin. That includes the script message handler, delegates, URL scheme tasks and MyGo's main-thread dispatch.
4. **The size goes negative.** If the suspension lands while the main thread is in Go code, origin − SP is negative, and as a `size_t` it is close to 2^64. `gatherConservativeRoots` passes it to `growBuffer`, which calls `fastMalloc` (not `tryFastMalloc`) for twice that. libpas fails the allocation and brks.
5. **Go stays silent.** Go's signal handler gets the SIGTRAP on a thread it does not know and re-raises it with the default action. The process exits with "Trace/BPT trap: 5" and no Go traceback.

Some notes:
- This is not specific to purego: cgo callbacks also run on goroutine stacks.
- JSC could be more defensive here, but apps cannot wait for that.
- MyGo can avoid the crash by never letting WebKit run JSC on the main thread.

## Which WebKit calls run JSC in the app process

I tested this with a plain Swift + `WKWebView` program (no Go) on the same machine. Each row does 20,000 operations under lldb, with breakpoints on the `JSC::VM` constructor and on `JSC::JSLock::lock`. "Lock" counts only calls that were not inlined, so only "yes" versus "no" matters.

| What the app does | JSC VM created in the app process | JSC lock taken |
|---|---|---|
| nothing (just loads a page) | no | no |
| page calls `webkit.messageHandlers.x.postMessage(string)` (MyGo's bridge) | **yes** | **yes** |
| page calls `webkit.messageHandlers.x.postMessage(object)` | **yes** | **yes** |
| `evaluateJavaScript:completionHandler:` returning an object | **yes** | **yes** |
| `callAsyncJavaScript:…completionHandler:` returning an object (MyGo's `CallAsyncFunction`) | **yes** | **yes** |
| either of the two returning `undefined` | **yes** | not seen |
| `evaluateJavaScript:completionHandler:nil` (how MyGo's darwin `window.Eval` sends replies and events to the page) | no | no |
| `callAsyncJavaScript` with a syntax error | no | no |
| `callAsyncJavaScript` whose function throws | no | no |
| page `fetch`es a POST to a `WKURLSchemeHandler` scheme (body read from `request.HTTPBody`) | no | no |

In the `post` row, WebKit's GC helper threads (`Heap Helper Thread`) also show up in the app process. In the last row, all 20,000 bodies (40 MB) arrived intact.

## Suggested fix

- **JS → Go (this fixes the crash for normal apps).** On macOS, when the page is served by a MyGo scheme, have the bridge send its messages as a `fetch` POST to the page's own origin. The `WKURLSchemeHandler` gets the body as `NSData`, with no JavaScriptCore involved. `internal/darwin/scheme.go` already reads `HTTPBody`, so the scheme handler can recognize a reserved path and hand each message to the window's `Message` handler, just as `didReceiveScriptMessage` does today.
  - To keep messages in order: queue them, send one batch at a time joined by `\n` (messages are `secret + JSON`, so they contain no raw newline), and send the next batch when the response comes back.
  - Fall back to `postMessage` when the page is not on a MyGo scheme (dev server, remote pages), or when the request fails (for example, a CSP `connect-src` that blocks it).
  - Security stays the same: the bridge runs only in the main frame and keeps the secret in its closure, and Go still checks the secret.
  - In the Swift test above, this path created no JSC VM in the app process.
- **Go → JS results (`Page.Eval`, `CallAsyncFunction`, `PictureInPictureActive`).** Do not let the completion handler receive a value: even `undefined` makes WebKit create the VM. Instead:
  - Send the JSON result back over the same scheme transport, tagged with an id.
  - Then either use `evaluateJavaScript:completionHandler:nil`, or keep `callAsyncJavaScript` and end the function by throwing a sentinel error that Go treats as "the result was sent".
  - Errors reach the completion handler without JSC, so the current expression/statement fallback on `SyntaxError` keeps working.
  - If the page navigates before the result arrives, fail the pending evals when the next navigation commits.
- **No JSC VM in the app process at all.** As long as the VM exists and the main thread has used it, any GC of that VM can crash the app, so every path above matters. MyGo cannot keep Go code off the main thread.
- **Linux.** WebKitGTK also hands script messages to the UI process as `JSCValue`s. If Go callbacks run on that thread there, the same crash may be possible. I have not checked.

There is no workaround on the app side: the bridge transport is internal to MyGo.
