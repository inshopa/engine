package value

import (
	"errors"
	"time"
)

// Missing denotes an absent record in the caller's authorized scope.
var Missing = errors.New("missing commerce record")

type String struct {
	String string
	Valid  bool
}
type Int16 struct {
	Int16 int16
	Valid bool
}
type Int32 struct {
	Int32 int32
	Valid bool
}
type Int64 struct {
	Int64 int64
	Valid bool
}
type Time struct {
	Time  time.Time
	Valid bool
}

func Text(s *string) String {
	if s == nil {
		return String{}
	}
	return String{*s, true}
}
