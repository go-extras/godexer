package diag

// Codes of diagnostics. They are defined in spec/diagnostics.yaml and are the
// same in every implementation of the language.
const (
	InvalidText         = "GDX1001"
	InvalidIndentation  = "GDX1002"
	InvalidNumber       = "GDX1003"
	InvalidString       = "GDX1004"
	InvalidInsertion    = "GDX1005"
	InvalidBlockLiteral = "GDX1006"
	InvalidCharacter    = "GDX1007"
	UnbalancedBracket   = "GDX1008"
	UnexpectedToken     = "GDX1101"
	TooDeep             = "GDX1102"
	Repeated            = "GDX1201"
	MissingPart         = "GDX1202"
	ConflictingParts    = "GDX1203"
	NotStatic           = "GDX1204"
	ReservedName        = "GDX1205"
)
