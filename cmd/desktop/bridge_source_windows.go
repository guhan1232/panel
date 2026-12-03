//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// The pinned go-webview2 version discards WebMessageReceivedEventArgs.Source.
// This adapter replaces ONLY that instance's event Invoke, before navigation.
// No functions are registered with the library's source-blind Bind dispatcher.
// Keep the private-field dependency here, validate its shape, and fail closed on
// incompatible library changes. COM vtable slots are defined by WebView2's ABI.
type sourceBridge struct {
	chromium *edge.Chromium
	handler  unsafe.Pointer
	original *[4]uintptr
	vtable   [4]uintptr
	pinner   runtime.Pinner
}

func installSourceBridge(w webview2.WebView, receive func(string, string)) (*sourceBridge, error) {
	v := reflect.ValueOf(w)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return nil, errors.New("unsupported WebView implementation")
	}
	field := v.Elem().FieldByName("browser")
	if !field.IsValid() || !field.CanAddr() || field.Kind() != reflect.Interface {
		return nil, errors.New("WebView browser API changed; bridge disabled")
	}
	browser := reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Interface()
	chromium, ok := browser.(*edge.Chromium)
	if !ok || chromium == nil {
		return nil, errors.New("unsupported WebView browser; bridge disabled")
	}
	handler := reflect.ValueOf(chromium).Elem().FieldByName("webMessageReceived")
	if !handler.IsValid() || handler.Kind() != reflect.Pointer || handler.IsNil() {
		return nil, errors.New("WebView message API changed; bridge disabled")
	}
	shape := handler.Type().Elem()
	if shape.Kind() != reflect.Struct || shape.NumField() < 1 || shape.Field(0).Name != "vtbl" || shape.Field(0).Offset != 0 {
		return nil, errors.New("WebView message ABI changed; bridge disabled")
	}
	vtType := shape.Field(0).Type
	if vtType.Kind() != reflect.Pointer || vtType.Elem().Size() != 4*unsafe.Sizeof(uintptr(0)) {
		return nil, errors.New("WebView message vtable changed; bridge disabled")
	}
	h := handler.UnsafePointer()
	original := *(**[4]uintptr)(h)
	if original == nil || original[3] == 0 {
		return nil, errors.New("WebView message handler missing; bridge disabled")
	}
	b := &sourceBridge{chromium: chromium, handler: h, original: original, vtable: *original}
	b.vtable[3] = windows.NewCallback(func(_ uintptr, _ uintptr, args unsafe.Pointer) uintptr {
		deliverWebMessage(args, receive)
		return 0 // S_OK; never forward to the source-blind library callback
	})
	b.pinner.Pin(&b.vtable)
	*(**[4]uintptr)(h) = &b.vtable
	return b, nil
}

func (b *sourceBridge) close() {
	*(**[4]uintptr)(b.handler) = b.original
	b.pinner.Unpin()
	runtime.KeepAlive(b.chromium)
}

// Event args, not JS parameters or the current URL, determine the sender.
// Slot 3: get_Source; slot 5: TryGetWebMessageAsString. Any HRESULT failure
// drops the event, including non-string messages and unavailable source.
func deliverWebMessage(args unsafe.Pointer, receive func(string, string)) {
	source, err := eventString(args, 3)
	if err != nil {
		return
	}
	message, err := eventString(args, 5)
	if err == nil {
		receive(source, message)
	}
}

func eventString(args unsafe.Pointer, slot int) (string, error) {
	if args == nil {
		return "", errors.New("missing WebView event")
	}
	vt := *(**[6]uintptr)(args)
	if vt == nil || vt[slot] == 0 {
		return "", errors.New("missing WebView event getter")
	}
	var text *uint16
	hr, _, _ := syscall.SyscallN(vt[slot], uintptr(args), uintptr(unsafe.Pointer(&text)))
	if text != nil {
		defer windows.CoTaskMemFree(unsafe.Pointer(text))
	}
	if int32(hr) < 0 || text == nil {
		return "", fmt.Errorf("WebView event getter failed: %x", hr)
	}
	return windows.UTF16PtrToString(text), nil
}

func managementSource(source, origin string) bool {
	u, err := url.Parse(source)
	if err != nil || u.User != nil || u.Opaque != "" || u.RawPath != "" {
		return false
	}
	return origin != "" && u.Scheme+"://"+u.Host == origin && (u.Path == "/" || u.Path == "")
}

func (b *bridge) bind(name string, fn any) error {
	v := reflect.ValueOf(fn)
	if v.Kind() != reflect.Func || v.Type().NumOut() != 1 {
		return errors.New("bridge binding must return one value")
	}
	if b.bindings == nil {
		b.bindings = make(map[string]reflect.Value)
	}
	b.bindings[name] = v
	return nil
}

func (b *bridge) callFromSource(source, message string) (int, any, error) {
	var request struct {
		ID     int               `json:"id"`
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal([]byte(message), &request); err != nil {
		return 0, nil, err
	}
	// Only the non-sensitive return-home action is available to remote pages.
	if request.Method != "appHome" && !managementSource(source, b.mgrOrigin) {
		return request.ID, nil, errors.New("management bridge requires the local management page")
	}
	fn, ok := b.bindings[request.Method]
	if !ok || len(request.Params) != fn.Type().NumIn() {
		return request.ID, nil, errors.New("invalid bridge method or arguments")
	}
	args := make([]reflect.Value, len(request.Params))
	for i, raw := range request.Params {
		arg := reflect.New(fn.Type().In(i))
		if err := json.Unmarshal(raw, arg.Interface()); err != nil {
			return request.ID, nil, err
		}
		args[i] = arg.Elem()
	}
	return request.ID, fn.Call(args)[0].Interface(), nil
}

func (b *bridge) receive(source, message string) {
	id, result, err := b.callFromSource(source, message)
	if !managementSource(source, b.mgrOrigin) {
		return // no data or error responses to remote documents
	}
	method, value := "resolve", result
	if err != nil {
		method, value = "reject", err.Error()
	}
	// Do not queue replies through Dispatch: a pending navigation must not
	// deliver local management data into a remote document's replacement _rpc.
	b.w.Eval(fmt.Sprintf(`if(location.origin===%s && location.pathname==='/') {
		var r=window._rpc && window._rpc[%d]; if(r){r.%s(%s); delete window._rpc[%d];}
	}`, mustJSON(b.mgrOrigin), id, method, mustJSON(value), id))
}
