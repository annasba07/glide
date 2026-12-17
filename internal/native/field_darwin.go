//go:build darwin

package native

import (
	"image"

	"github.com/ebitengine/purego/objc"
	"glide/internal/agent"
)

type axField struct{ node objc.ID }

func matchAXField(node, info objc.ID, area image.Rectangle, q *fieldQuery) error {
	role := nsString(valueAt(info, 8, cfTextType()))
	if role != "AXTextField" && role != "AXTextArea" {
		return nil
	}
	i := q.index(nsString(valueAt(info, 0, cfTextType())))
	j := q.index(nsString(valueAt(info, 1, cfTextType())))
	if i >= 0 && j >= 0 && i != j {
		return agent.ErrLabelAmbiguous
	}
	i = max(i, j)
	if i < 0 {
		return nil
	}
	enabled := valueAt(info, 4, cfBoolType())
	bounds := axBounds(info, 2)
	subrole := nsString(valueAt(info, 5, cfTextType()))
	id := nsString(valueAt(info, 9, cfTextType()))
	if id == "" || bounds.Empty() || !bounds.In(area) || enabled == 0 || !objc.Send[bool](enabled, sel("boolValue")) ||
		(subrole != "" && subrole != "AXSearchField") {
		return agent.ErrLabelBlocked
	}
	return q.add(i, bounds, role+"."+id, axField{cfRetain(node)})
}

func (v axField) release() { cfRelease(v.node) }

func (v axField) read() (string, error) {
	key := axString("AXValue")
	var ok uint8
	if axSettable(v.node, key, &ok) != 0 || ok != 1 {
		return "", agent.ErrLabelBlocked
	}
	var value objc.ID
	if axCopy(v.node, key, &value) != 0 || value == 0 {
		return "", agent.ErrField
	}
	defer cfRelease(value)
	if cfType(value) != cfTextType() || value.Send(sel("length")) > agent.MaxText*2 {
		return "", agent.ErrField
	}
	text := nsString(value)
	// UTF8String is NUL-terminated. Reject truncation rather than verifying
	// a prefix of the actual value. NSUTF8StringEncoding is 4.
	if int(value.Send(sel("lengthOfBytesUsingEncoding:"), uintptr(4))) != len(text) {
		return "", agent.ErrField
	}
	return text, nil
}

func (v axField) set(value string) error {
	if axSet(v.node, axString("AXValue"), axString(value)) != 0 {
		return agent.ErrEffect
	}
	return nil
}
