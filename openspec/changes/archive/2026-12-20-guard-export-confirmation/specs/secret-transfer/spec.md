# Spec Delta

## ADDED Requirements

### Requirement: Paired export input on macOS and Linux

Interactive export SHALL accept LF, CR and CRLF between an entry and its
confirmation. If the pair fails, export SHALL discard pending terminal
input before restoring echo and SHALL NOT wait for a confirmation after
rejecting the first entry.

#### Scenario: Rejected first entry

- **WHEN** an empty or too-short entry and a confirmation are pasted together
- **THEN** export exits 2 and the next terminal reader cannot read the confirmation

#### Scenario: CRLF between entries

- **WHEN** two matching valid entries are pasted with CRLF line endings
- **THEN** export accepts the confirmation and the terminal returns to its previous mode
