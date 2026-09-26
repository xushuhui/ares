package contextkeys

type key string

const HandlerError key = "handler_error"

// ErrorBox is a mutable holder for a handler's error, installed on the
// request context by the logger middleware before it calls the next
// handler. The framework fills it in when a handler returns an error.
//
// A box (rather than storing the error directly via context.WithValue) is
// required because any middleware between the logger and the framework's
// handler wrapper that itself calls r.WithContext would create a new
// *http.Request pointer; a value stored later via "*r = ..." on that new
// pointer would never be visible to the logger, which is still holding the
// original pointer. The box is reachable from any descendant context
// because context.Value lookups walk up the parent chain, so it survives
// any number of such substitutions.
type ErrorBox struct {
	Err error
}
