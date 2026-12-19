package diag

// Codes of diagnostics. They are defined in spec/diagnostics.yaml, with their
// positions, and are the same in every implementation of the language.

// Codes for text and tokens.
const (
	InvalidText         = "GDX1001"
	InvalidIndentation  = "GDX1002"
	InvalidNumber       = "GDX1003"
	InvalidString       = "GDX1004"
	InvalidInsertion    = "GDX1005"
	InvalidBlockLiteral = "GDX1006"
	InvalidCharacter    = "GDX1007"
	UnbalancedBracket   = "GDX1008"
)

// Codes for grammar.
const (
	UnexpectedToken = "GDX1101"
	TooDeep         = "GDX1102"
)

// Codes for cardinality and combinations.
const (
	Repeated         = "GDX1201"
	MissingPart      = "GDX1202"
	ConflictingParts = "GDX1203"
	NotStatic        = "GDX1204"
	ReservedName     = "GDX1205"
)

// Codes of the YAML form (spec/yaml.md).
const (
	MalformedYAML      = "GDX1301"
	UnsupportedYAML    = "GDX1302"
	DuplicateYAMLKey   = "GDX1303"
	UnexpectedKey      = "GDX1304"
	UnexpectedNode     = "GDX1305"
	AmbiguousScalar    = "GDX1306"
	UnsupportedVersion = "GDX1307"
)

// Codes for names.
const (
	UnknownName          = "GDX2001"
	UnknownField         = "GDX2002"
	UnknownFunction      = "GDX2003"
	UnknownCommand       = "GDX2004"
	UnknownType          = "GDX2005"
	DuplicateDeclaration = "GDX2006"
	Shadowing            = "GDX2007"
	DependencyCycle      = "GDX2008"
	NotVisible           = "GDX2009"
)

// Codes for modules, extensions and targets.
const (
	ModuleNotFound         = "GDX2101"
	ExtensionNotAvailable  = "GDX2102"
	NoEntryPoint           = "GDX2103"
	NotSupported           = "GDX2104"
	CapabilityNotSupported = "GDX2105"
	InvalidPath            = "GDX2106"
	FileTooLarge           = "GDX2107"
)

// Codes for arguments and bindings.
const (
	TooManyArguments = "GDX2201"
	UnknownArgument  = "GDX2202"
	MissingArgument  = "GDX2203"
	DuplicateBinding = "GDX2204"
	InvalidForward   = "GDX2205"
	MissingResource  = "GDX2206"
	UnsatisfiedSlot  = "GDX2207"
	NotConstant      = "GDX2208"
	TraitConflict    = "GDX2209"
)

// Codes for types.
const (
	TypeMismatch              = "GDX2301"
	IncompatiblePipelineStage = "GDX2302"
	MissingValueRead          = "GDX2303"
	NullValueRead             = "GDX2304"
	InvalidTypeArguments      = "GDX2305"
	InvalidOperands           = "GDX2306"
	CannotInferType           = "GDX2307"
	ConstantOutOfRange        = "GDX2308"
	DuplicateCase             = "GDX2309"
	InvalidPattern            = "GDX2310"
)

// Codes for protected values and resources.
const (
	SensitiveValueDisclosed = "GDX2401"
	ResourceEscape          = "GDX2402"
)

// Codes for command lines and scripts.
const (
	UnclosedQuote      = "GDX2501"
	ShellCharacter     = "GDX2502"
	MisplacedInsertion = "GDX2503"
)

// Codes for evaluation.
const (
	IntegerOverflow        = "GDX4001"
	DivisionByZero         = "GDX4002"
	NotFinite              = "GDX4003"
	IndexOutOfRange        = "GDX4004"
	InvalidArgument        = "GDX4005"
	ConversionFailed       = "GDX4006"
	DuplicateKey           = "GDX4007"
	DynamicTypeMismatch    = "GDX4009"
	NoMatchingCase         = "GDX4010"
	InvalidComputedPattern = "GDX4011"
	LimitExceeded          = "GDX4012"
	ValueNotKept           = "GDX4013"
)

// Codes for the execution of operations.
const (
	ExplicitFailure   = "GDX5001"
	NoPrivateDelivery = "GDX5002"
	Timeout           = "GDX5003"
	Canceled          = "GDX5004"
	ConditionFailed   = "GDX5005"
	OperationFailed   = "GDX5006"
	UnsupportedSystem = "GDX5007"
	DataTooLarge      = "GDX5008"
)

// Codes for processes.
const (
	UnacceptedExitCode = "GDX5101"
	ProgramNotFound    = "GDX5102"
	StartFailed        = "GDX5103"
	EndedBySignal      = "GDX5104"
)

// Codes for files.
const (
	FileNotFound     = "GDX5201"
	PermissionDenied = "GDX5202"
	WrongFileKind    = "GDX5203"
	FileError        = "GDX5204"
	NotText          = "GDX5205"
)

// Codes for sessions.
const (
	HostUnreachable      = "GDX5301"
	HostKeyRejected      = "GDX5302"
	AuthenticationFailed = "GDX5303"
	ConnectionLost       = "GDX5304"
	ElevationFailed      = "GDX5305"
)

// Codes for resumed runs.
const (
	UnknownOutcome = "GDX5401"
)

// Codes for network operations.
const (
	ServerUnreachable   = "GDX5501"
	ServerNotTrusted    = "GDX5502"
	UnacceptedStatus    = "GDX5503"
	RequestRefused      = "GDX5504"
	TransferInterrupted = "GDX5505"
	DigestMismatch      = "GDX5506"
)

// Codes for external data.
const (
	MalformedDocument    = "GDX6101"
	DuplicateDocumentKey = "GDX6102"
	InvalidExternalData  = "GDX6103"
	PathNotFound         = "GDX6104"
	UnsupportedDocument  = "GDX6105"
)
