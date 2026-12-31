// Expr.g4 is the source of the generated parser in this directory.
//
// expr_base_listener.go, expr_lexer.go, expr_listener.go and expr_parser.go
// are generated from this grammar by ANTLR 4.13.2 with the Go target. Do not
// edit them by hand: change the grammar, then generate again. The repository
// has no script for it, so run the generator by hand. It needs Java 11 or
// newer.
//
//     curl -O https://www.antlr.org/download/antlr-4.13.2-complete.jar
//
// Keep the jar out of the repository, and run this in the current directory:
//
//     java -jar <jar dir>/antlr-4.13.2-complete.jar -Dlanguage=Go -package expr Expr.g4
//
// The generator also writes *.interp and *.tokens files, which are not kept,
// so delete them. Run goimports -w on the generated files, because it puts all
// imports in one group. Then build and test this package against the runtime
// in go.mod.
//
// The runtime dependency in log/go.mod is antlr/v4 v4.13.1, one patch release
// behind the generator, and it is left that way: the generated code is compiled
// against that runtime and carries no version check of its own, so a call the
// runtime does not have fails to build instead of failing at run time.
grammar Expr;

// ----------------------------------
// Lexer Rules
// ----------------------------------

// Identifier for type names, field names, or symbolic constants
// Examples: MyType, field_name, CONSTANT
IDENT : [a-zA-Z_][a-zA-Z0-9_]* ;

// String literal: double-quoted string with optional escape sequences.
// Go escape sequences plus JSON's "\/" (unquoted as "/") are accepted.
// Examples: "hello", "line\nbreak", "a\/b"
STRING
    : '"' ( ~["\\] | '\\' ["\\/bfnrt] )* '"'
    ;

// Integer literal: optional sign, decimal or hexadecimal
// Examples: 42, -17, +0xFF
INTEGER
    : ('+' | '-')? DIGIT+ | '0x' HEX_DIGIT+
    ;

// Floating-point number: optional sign, decimal with optional fraction and exponent
// Examples: 3.14, -0.5, +2E10, .25e-2
FLOAT
    : ('+' | '-')? ( DIGIT+ ('.' DIGIT+)? | '.' DIGIT+ ) (('E' | 'e') ('+'|'-')? DIGIT+ )?
    ;

// Fragments
fragment DIGIT     : '0'..'9';
fragment LETTER    : 'A'..'Z' | 'a'..'z';
fragment HEX_DIGIT : DIGIT | 'A'..'F' | 'a'..'f';

// Whitespace (spaces, tabs, newlines) are skipped
WS : [ \t\r\n]+ -> skip ;

// ----------------------------------
// Parser Rules
// ----------------------------------

// Root node: entry point of the parser
// Ensures that the entire input is a single expression
root: expr EOF ;

// Main expression: a type name with optional key-value pairs enclosed in braces
// Example: TypeName { field1 = "value1", field2 = NestedType { ... }, field3 = rawValue }
expr
    : IDENT '{' innerExprList? '}'
    ;

// List of key-value assignments inside an expression
// Commas between entries are optional; trailing comma is allowed
// Example: field1 = 1, field2 = 2,
innerExprList
    : innerExpr (',' innerExpr)* ','?
    ;

// Key-value assignment: field is assigned a value
// Example: foo = "bar"
innerExpr
    : fieldAccess '=' value
    ;

// Field access supports:
// - Simple fields: foo
// - Nested fields: foo.bar
// - Array indices: foo[0]
// - Combined: foo.bar[1].baz
fieldAccess
    : IDENT ('.' IDENT | '[' INTEGER ']')*
    ;

// Value can be:
// - A string literal
// - An identifier (e.g., a symbolic constant or raw value)
// - An integer or floating-point number
// - A nested expression (type with braces)
// Examples: "hello", true, 42, 3.14, NestedType { ... }
value
    : IDENT | STRING | INTEGER | FLOAT | expr ;
