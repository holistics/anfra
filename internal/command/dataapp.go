package command

import (
	"fmt"
	"log/slog"
)

// CallOrigin is where a call started: its provenance, as the caller says it.
// No op runs differently for it, and it's never part of a cache key. anfra
// logs it with the request, and a host may read it, as these docs define it,
// to decide what the caller may do: anfra serve holds a call from a Data App to
// the datasets the Data App lists.
type CallOrigin struct {
	DataApp *DataAppCall `json:"data_app,omitempty" doc:"the Data App the call started in, and which of its queries or filter controls it is for, as its page says it: none of them for a call for its page as a whole"`
}

// Check refuses a call origin that says two things at once.
func (o *CallOrigin) Check() error {
	if o == nil {
		return nil
	}
	return o.DataApp.Check("call_origin.data_app")
}

// LogAttrs are the request log's attributes for o: none without one.
func (o *CallOrigin) LogAttrs() []slog.Attr {
	if o == nil {
		return nil
	}
	return o.DataApp.LogAttrs()
}

// DataAppCall is the Data App a call comes from, and what in it the call is
// for (CallOrigin): its app and a query or a filter control, or none of them
// for a call for its page as a whole, such as the datasets it uses.
type DataAppCall struct {
	ID     string `json:"id" minLength:"1" doc:"the Data App's id: its path in the repo, such as apps/sales.html"`
	App    int    `json:"app,omitempty" minimum:"0" doc:"which of the Data App's apps the call is for, by the order its page created them: 0 for the first"`
	Query  string `json:"query,omitempty" doc:"the name of that app's query the call runs or exports. Not with filter."`
	Filter string `json:"filter,omitempty" doc:"the name of that app's filter control the call suggests values for. Not with query."`
}

// Check refuses a call that names both a query and a filter. arg is the
// field's name, for the refusal.
func (c *DataAppCall) Check(arg string) error {
	if c != nil && c.Query != "" && c.Filter != "" {
		return InvalidArg(arg+".filter", "invalid", "a call is for one query or one filter control, so it can't name both")
	}
	return nil
}

// LogAttrs are the request log's attributes for c (http.request's data_app
// and data_app_call): none without one.
func (c *DataAppCall) LogAttrs() []slog.Attr {
	if c == nil {
		return nil
	}
	attrs := []slog.Attr{slog.String("data_app", c.ID)}
	if call := c.call(); call != "" {
		attrs = append(attrs, slog.String("data_app_call", call))
	}
	return attrs
}

// call is what in the Data App the call is for, as data_app_call logs it:
// the app's place, the kind, then the name, such as 0/query/byDept or
// 0/filter/region. Only the name may hold a slash, since it's the rest.
// None when it names neither.
func (c *DataAppCall) call() string {
	switch {
	case c.Query != "":
		return fmt.Sprintf("%d/query/%s", c.App, c.Query)
	case c.Filter != "":
		return fmt.Sprintf("%d/filter/%s", c.App, c.Filter)
	}
	return ""
}
