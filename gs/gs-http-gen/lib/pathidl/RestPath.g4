// RestPath.g4 is the source of the generated parser in this directory.
//
// restpath_base_listener.go, restpath_lexer.go, restpath_listener.go and
// restpath_parser.go are generated from this grammar by ANTLR 4.13.2 with the
// Go target. Do not edit them by hand: change the grammar, then generate
// again. The repository has no script for it, so run the generator by hand.
// It needs Java 11 or newer.
//
//     curl -O https://www.antlr.org/download/antlr-4.13.2-complete.jar
//
// Keep the jar out of the repository, and run this in the current directory:
//
//     java -jar <jar dir>/antlr-4.13.2-complete.jar -Dlanguage=Go -package pathidl RestPath.g4
//
// The generator also writes *.interp and *.tokens files, which are not kept,
// so delete them. Run goimports -w on the generated files, because it puts all
// imports in one group. Then build and test this package against the runtime
// in gs-http-gen/go.mod.
grammar RestPath;

// ----------------------
// Top-level rule: a path consists of multiple segments
// ----------------------
path
    : '/' segment ( '/' segment )*
    ;

// ----------------------
// Path segment types
// ----------------------
segment
    : STATIC_SEGMENT       // Static segment
    | paramSegment         // Colon-style :param or :param* (wildcard)
    | bracedParam          // Curly-brace style {param} or {param...} (wildcard)
    ;

// ----------------------
// Static path segment, e.g., "users", "books"
// ----------------------
STATIC_SEGMENT
    : [a-zA-Z0-9_-]+
    ;

// ----------------------
// Colon-style parameter :param or :param* (wildcard)
// ----------------------
paramSegment
    : ':' name=STATIC_SEGMENT (wildcard='*')?
    ;

// ----------------------
// Curly-brace style parameter {param} or {param...} (wildcard)
// ----------------------
bracedParam
    : '{' name=STATIC_SEGMENT (wildcard='...')? '}'
    ;
