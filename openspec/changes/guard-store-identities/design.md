# Design

## Context

The pass dependency opens when the binary exists. Its metadata listing returns
an empty set for an absent prefix and preserves directory entry spelling.
Windows compares the entire credential target without case distinctions.

## Goals / Non-Goals

Keep checks read-only and preserve the existing storage formats. A dry run
cannot prove GPG access or prevent concurrent changes to the store.

## Decisions

Check recipient metadata only when pass actually wins backend selection.
A root-only check would reject stores initialized in subdirectories.
Consult the destination filesystem for aliases because applying a global
case fold would merge distinct records on case-sensitive volumes. Keep
Windows service selection consistent with its native credential comparator.

## Risks / Trade-offs

Filesystem checks can fail. Refuse ambiguous writes and report unavailable
metadata. Do not create probe files or invoke pass to test a dry run.
