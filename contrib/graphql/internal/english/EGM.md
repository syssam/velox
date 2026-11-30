# english

## Overview
Holds the one English rule that the generated godoc, the generator's error
messages and the runtime's error messages share: the indefinite article of
a name.

## Interface
- [english.go:Article] `Article(word string) string` returns "a" or "an".

## Invariants
- [english.go:Article] The word is lower-cased first, and an empty word gets
  "a".
- [english.go:Article] A word starting with a, e, i or o gets "an". A word
  starting with u gets "an" only when it has at least three letters and its
  next two letters are consonants (Under, Umbrella). Otherwise it gets "a"
  (User, Unit). There is no dictionary, so Hour gets "a".
- [english.go:isConsonant] Every a-z letter except a, e, i, o and u is a
  consonant, y included.

## Side Effects
- None.

## Verification
- Run: `cd contrib/graphql && go test ./internal/english/...`
