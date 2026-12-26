package config

// dispat's own wording for a `$ref` that names no file.
//
// The kit loader also reads a `$ref` written as an object, or holding one in
// its list, as a script condition. dispat turns conditions off, and its
// configuration language has never had them, so an object there is refused as
// a target that names no file, at the index it sits at, exactly as before.
// The sentences are dispat's published wording; kit's own name the condition
// syntax dispat does not offer.

import (
	"errors"
	"fmt"
	"strings"

	lib "github.com/yohimik/kit/pkg/config"
)

const (
	refKey = lib.DefaultRefKey

	refTargetErrorMessage   = "$ref must name another config file, or a list of them"
	refNoFilesErrorFormat   = "%s names no files: the list must hold at least one path"
	refEntryErrorFormat     = "%s[%d] must name another config file"
	kitRefNoFilesFormat     = "%s (%s list must hold at least one path)"
	kitRefEntryFormat       = "%s (invalid entry %s[%%d])"
	kitRefEntryMatchedCount = 1

	// strings.LastIndex reports a sentence it did not find as this.
	sentenceNotFound = -1
)

// refTargetMask stands in for an object-shaped `$ref` target. Any value that
// is neither a path nor a list makes the loader refuse the reference as one
// naming no file, and false is the one no parser can mistake for a path.
const refTargetMask = false

// refWordedError is a load failure whose refused `$ref` reads in dispat's
// sentence. The loader's own error stays underneath, so errors.Is and
// errors.As still find lib.ErrRefTarget and the key that held the value.
type refWordedError struct {
	err        error
	kitText    string
	dispatText string
}

// Error replaces the last occurrence of the loader's sentence. The refusal is
// named once, by the innermost file that holds it, and that file's message
// ends the rendering; an earlier occurrence is text a directory, a key or a
// referenced path happens to hold, and stays as written.
func (e *refWordedError) Error() string {
	text := e.err.Error()
	at := strings.LastIndex(text, e.kitText)
	if at == sentenceNotFound {
		return text
	}
	return text[:at] + e.dispatText + text[at+len(e.kitText):]
}

func (e *refWordedError) Unwrap() error { return e.err }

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

// restoreRefWording words the loader's refusal of a `$ref` target as dispat
// always has. The refusal sits under every file that referenced the one
// holding it, each of which already printed the loader's text into its own
// message, so the sentence is replaced in the rendering as a whole. Any other
// error is returned as it is.
func restoreRefWording(err error) error {
	keyErr := innermostRefKeyError(err)
	if keyErr == nil {
		return err
	}
	kitText := keyErr.Unwrap().Error()
	dispatText, ok := dispatRefWording(kitText)
	if !ok {
		return err
	}
	return &refWordedError{err: err, kitText: kitText, dispatText: dispatText}
}

// innermostRefKeyError finds the key a refused target was written under. A
// reference read through another file carries that file's key too, and the
// innermost one is the key that holds the bad value. The loader wraps one
// error at a time, so the chain has no branches to search.
func innermostRefKeyError(err error) *lib.KeyError {
	if !errors.Is(err, lib.ErrRefTarget) {
		return nil
	}
	if inner := innermostRefKeyError(errors.Unwrap(err)); inner != nil {
		return inner
	}
	keyErr, _ := err.(*lib.KeyError)
	return keyErr
}

func dispatRefWording(kitText string) (string, bool) {
	if kitText == lib.ErrRefTarget.Error() {
		return refTargetErrorMessage, true
	}
	if kitText == fmt.Sprintf(kitRefNoFilesFormat, lib.ErrRefTarget, refKey) {
		return fmt.Sprintf(refNoFilesErrorFormat, refKey), true
	}
	var index int
	entryFormat := fmt.Sprintf(kitRefEntryFormat, lib.ErrRefTarget, refKey)
	matched, err := fmt.Sscanf(kitText, entryFormat, &index)
	// Sscanf stops at the end of its format, so the text is rendered back to
	// confirm nothing followed the index it read.
	if err == nil && matched == kitRefEntryMatchedCount && fmt.Sprintf(entryFormat, index) == kitText {
		return fmt.Sprintf(refEntryErrorFormat, refKey, index), true
	}
	return "", false
}
