package model

import "slices"

// Local constrained decoding reduces invalid proposals. Every provider's
// output still passes through the same independent parser.
func shape(ops []string, fields ...string) object {
	// The local decoder emits properties in schema order. A Go map would
	// sort "off" before "op", forcing the model to predict state lists
	// before it has even chosen what kind of proposal to make.
	props := struct {
		Op   object `json:"op"`
		On   object `json:"on,omitempty"`
		Off  object `json:"off,omitempty"`
		Then object `json:"then,omitempty"`
		Text object `json:"text,omitempty"`
		X    object `json:"x,omitempty"`
		Y    object `json:"y,omitempty"`
		X2   object `json:"x2,omitempty"`
		Y2   object `json:"y2,omitempty"`
		N    object `json:"n,omitempty"`
		MS   object `json:"ms,omitempty"`
	}{Op: object{"type": "string", "enum": ops}}
	intFields := map[string]*object{"x": &props.X, "y": &props.Y, "x2": &props.X2, "y2": &props.Y2, "n": &props.N, "ms": &props.MS}
	for _, key := range fields {
		switch key {
		case "text":
			props.Text = object{"type": "string"}
		case "on", "off":
			props.On = object{"type": "array", "items": object{"type": "string"}, "maxItems": 16}
			props.Off = props.On
		case "then":
			props.Then = object{"type": "string", "enum": []string{"stop", "continue"}}
		default:
			*intFields[key] = object{"type": "integer"}
		}
	}
	return object{"type": "object", "properties": props, "required": append([]string{"op"}, fields...), "additionalProperties": false}
}

var answerSchema = shape([]string{"done", "ask"}, "text")
var pointerShapes = []object{
	shape([]string{"click", "right", "double"}, "x", "y"),
	shape([]string{"scroll"}, "x", "y", "n"),
	shape([]string{"drag"}, "x", "y", "x2", "y2"),
}
var visualSchema = object{"anyOf": append([]object{answerSchema}, pointerShapes...)}
var inputShapes = slices.Concat(
	[]object{shape([]string{"locate", "type", "key", "ask", "done"}, "text")},
	pointerShapes,
	[]object{shape([]string{"wait"}, "ms")},
)
var followUpSchema = object{"anyOf": inputShapes}
var setShape = shape([]string{"set"}, "on", "off", "then")
var checkSchema = object{"anyOf": []object{setShape, shape([]string{"ask"}, "text")}}
var proposalSchema = object{"anyOf": append([]object{setShape}, inputShapes...)}
