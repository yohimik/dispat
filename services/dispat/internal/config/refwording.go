package config

// dispat's own wording for a `$ref` that names no file.
//
// The kit loader also reads a `$ref` written as an object, or holding one in
// its list, as a script condition. dispat turns conditions off, and its
// configuration language has never had them, so an object there is refused as
// a target that names no file, at the index it sits at, exactly as before.
// The sentences are dispat's published wording; kit's own name the condition
// syntax dispat does not offer. kit reports a refusal as data, a reason and an
// index, so the sentence is built from it rather than from kit's text.

import (
	"errors"
	"fmt"

	lib "github.com/yohimik/kit/pkg/config"
)

const (
	refKey = lib.DefaultRefKey

	refTargetErrorMessage = "$ref must name another config file, or a list of them"
	refNoFilesErrorFormat = "%s names no files: the list must hold at least one path"
	refEntryErrorFormat   = "%s[%d] must name another config file"
)

// refTargetMask stands in for an object-shaped `$ref` target. Any value that
// is neither a path nor a list makes the loader refuse the reference as one
// naming no file, and false is the one no parser can mistake for a path.
const refTargetMask = false

// maskObjectRefs wraps a parser so that every `$ref` object it reads, and
// every object inside a `$ref` list, reaches the loader as a non-path value.
func maskObjectRefs(parse lib.Unmarshal) lib.Unmarshal {
	return func(content []byte) (any, error) {
		doc, err := parse(content)
		if err != nil {
			return nil, err
		}
		maskRefNode(doc)
		return doc, nil
	}
}

// maskRefNode covers both map shapes a parser returns: YAML decodes a mapping
// with a key that is not a string as map[any]any, and the loader reads a
// `$ref` in it all the same.
func maskRefNode(node any) {
	switch value := node.(type) {
	case map[string]any:
		maskRefMap(value, refKey)
	case map[any]any:
		maskRefMap(value, any(refKey))
	case []any:
		for _, child := range value {
			maskRefNode(child)
		}
	}
}

// maskRefMap masks the `$ref` an object holds, then every object below it.
func maskRefMap[K comparable](object map[K]any, key K) {
	if target, isRef := object[key]; isRef {
		object[key] = maskRefTarget(target)
	}
	for _, child := range object {
		maskRefNode(child)
	}
}

func maskRefTarget(target any) any {
	switch value := target.(type) {
	case map[string]any, map[any]any:
		return refTargetMask
	case []any:
		for i, entry := range value {
			switch entry.(type) {
			case map[string]any, map[any]any:
				value[i] = refTargetMask
			}
		}
	}
	return target
}

// refWordedTargetError is a refused `$ref` target in dispat's sentence. The
// loader's refusal stays underneath, so errors.Is still finds lib.ErrRefTarget
// and errors.As the refusal itself.
type refWordedTargetError struct {
	refusal *lib.RefTargetError
}

func (e *refWordedTargetError) Error() string {
	switch e.refusal.Reason() {
	case lib.RefTargetEmptyList:
		return fmt.Sprintf(refNoFilesErrorFormat, e.refusal.RefKey())
	case lib.RefTargetEntry:
		return fmt.Sprintf(refEntryErrorFormat, e.refusal.RefKey(), e.refusal.Index())
	default:
		return refTargetErrorMessage
	}
}

func (e *refWordedTargetError) Unwrap() error { return e.refusal }

// restoreRefWording words the loader's refusal of a `$ref` target as dispat
// always has. Any other error is returned as it is.
func restoreRefWording(err error) error {
	if !errors.Is(err, lib.ErrRefTarget) {
		return err
	}
	return rewordRefTarget(err)
}

// rewordRefTarget rebuilds the loader's chain with the refusal at its end in
// dispat's sentence. Every file that referenced the one holding the refusal
// is a frame of that chain, and each frame renders its cause, so rebuilding
// the frames is what carries the sentence into every message above it.
func rewordRefTarget(err error) error {
	switch failure := err.(type) {
	case *lib.KeyError:
		return lib.NewKeyError(lib.KeyErrorOptions{
			OverrideSettings: lib.KeyErrorSettings{File: failure.File(), Key: failure.Key()},
			Dependencies:     lib.KeyErrorDependencies{Cause: rewordRefTarget(failure.Unwrap())},
		})
	case *lib.RefError:
		return lib.NewRefError(lib.RefErrorOptions{
			OverrideSettings: lib.RefErrorSettings{Target: failure.Target()},
			Dependencies:     lib.RefErrorDependencies{Cause: rewordRefTarget(failure.Unwrap())},
		})
	case *lib.RefTargetError:
		return &refWordedTargetError{refusal: failure}
	default:
		return err
	}
}
