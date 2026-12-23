---
title: "Sum types, and the segfault they found"
date: 2026-12-23
description: "Wick 5.3.0 adds sum types and fixes a compiler crash when checking undeclared variables in function bodies."
draft: false
---

Wick 5.3.0 adds sum types. A sum type is a value that is one of
several variants, and each variant can carry a payload:

    type Result = Text(string) | Number(i64)

    fn preserve(value: Result): Result {
        return value
    }

    fn main(): i32 {
        let result = preserve(Result.Text("sum type payload"))
        match result {
            Text(message) { wick_println(message) }
            Number(value) { wick_println("wrong variant") }
        }
        return 0
    }

Matches are exhaustive. Leave out a variant and the compiler
reports “non-exhaustive match for Result”; it does not identify
the missing variant. Under the hood a sum value is a tag plus a
payload slot, lowered to an LLVM struct.

Before writing this post I probed the edges of the feature to
see what actually worked. Some limits are deliberate for now:
one payload per variant, match is a statement rather than an
expression. One probe was not deliberate:

    let number: MaybeNumber = Empty

Constructing a variant without qualifying it crashed the
compiler with a segfault. So did this, which has nothing to do
with sum types:

    let x: i64 = nosuchthing

Any undeclared variable inside a function crashed the compiler.
The type checker recorded the error and returned nil, codegen
dereferenced the nil, and the recorded error was never printed.

The root cause was architectural. The semantic analyzer
registered function signatures but never checked function
bodies. Errors inside bodies were only caught where codegen
happened to duplicate the checking, and codegen's own
diagnostics were never gated on. The pipeline already aborted
on analyzer errors; the analyzer just never looked inside
functions.

The fix is to check function bodies in the analyzer, after all
signatures are registered so forward references and recursion
resolve. This pass skips generic function bodies and standalone
call statements, so an undeclared variable in an unused generic
body is not reported by the analyzer. Type inference also returns
a sentinel error type instead of nil now, so a missed check
produces a diagnostic instead of a crash.

Known limitations, so nobody has to discover them by crashing:

- One payload per variant
- Match is a statement, not an expression
- Nested sum types, a sum inside a sum, do not work yet
- Variants must be qualified and constructed with a call,
  even without a payload: MaybeNumber.Empty(), not Empty

The changelog has the short version. This is the story behind
two of its lines.
