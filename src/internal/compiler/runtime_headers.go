package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Grizak/libclang"

	"github.com/Grizak/Wick/src/internal/ast"
	"github.com/Grizak/Wick/src/internal/types"
)

func parseRuntimeHeaders(includeDir string) ([]ast.NodeExtern, error) {
	files, err := filepath.Glob(filepath.Join(includeDir, "*.h"))
	if err != nil {
		return nil, fmt.Errorf("find runtime headers in %q: %w", includeDir, err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no runtime headers found in %q", includeDir)
	}
	sort.Strings(files)

	// Create a translation unit that includes each runtime header.
	headerPaths := make(map[string]string, len(files))
	var source strings.Builder
	for _, file := range files {
		absPath, err := filepath.Abs(file)
		if err != nil {
			return nil, fmt.Errorf("resolve runtime header %q: %w", file, err)
		}
		absPath = filepath.Clean(absPath)
		headerPaths[absPath] = absPath
		fmt.Fprintf(&source, "#include %q\n", absPath)
	}

	tmp, err := os.CreateTemp("", "wick-runtime-*.c")
	if err != nil {
		return nil, fmt.Errorf("create temporary translation unit: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.WriteString(source.String()); err != nil {
		_ = tmp.Close()
		return nil, fmt.Errorf("write temporary translation unit: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return nil, fmt.Errorf("close temporary translation unit: %w", err)
	}

	unit, err := libclang.ParseUnit(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("parse runtime headers: %w", err)
	}
	defer unit.Destroy()

	var functions []ast.NodeExtern
	signatures := make(map[string]string)
	var walkErr error

	libclang.VisitChildren(unit.Cursor(), func(cursor, _ libclang.Cursor) libclang.ChildVisitResult {
		if walkErr != nil {
			return libclang.ChildVisit_Break
		}

		if cursor.Kind().String() != "FunctionDecl" {
			return libclang.ChildVisit_Recurse
		}

		file, line, column := cursor.Location()
		runtimeHeader, isRuntimeHeader := resolveRuntimeHeaderPath(file, headerPaths)
		if !isRuntimeHeader {
			return libclang.ChildVisit_Recurse
		}

		function, err := externFromCursor(cursor, runtimeHeader, line, column)
		if err != nil {
			walkErr = err
			return libclang.ChildVisit_Break
		}

		signature := externSignature(&function)
		if previous, exists := signatures[function.Name]; exists {
			if previous != signature {
				walkErr = fmt.Errorf(
					"%s:%d: conflicting declarations for runtime function %q",
					runtimeHeader, line, function.Name,
				)
				return libclang.ChildVisit_Break
			}
			return libclang.ChildVisit_Recurse
		}

		signatures[function.Name] = signature
		functions = append(functions, function)
		return libclang.ChildVisit_Recurse
	})

	if walkErr != nil {
		return nil, walkErr
	}
	return functions, nil
}

func resolveRuntimeHeaderPath(file string, headerPaths map[string]string) (string, bool) {
	absFile, err := filepath.Abs(file)
	if err == nil {
		absFile = filepath.Clean(absFile)
		if headerPath, exists := headerPaths[absFile]; exists {
			return headerPath, true
		}
	}

	for headerPath := range headerPaths {
		if absFile != "" && strings.EqualFold(absFile, headerPath) {
			return headerPath, true
		}
		if strings.EqualFold(filepath.Base(file), filepath.Base(headerPath)) {
			return headerPath, true
		}

		locationInfo, locationErr := os.Stat(absFile)
		headerInfo, headerErr := os.Stat(headerPath)
		if locationErr == nil && headerErr == nil && os.SameFile(locationInfo, headerInfo) {
			return headerPath, true
		}
	}

	return "", false
}

func externFromCursor(
	cursor libclang.Cursor,
	file string,
	line, column int,
) (ast.NodeExtern, error) {
	name := cursor.Spelling()

	returnType, err := cTypeToWick(cursor.Type().ResultType())
	if err != nil {
		return ast.NodeExtern{}, fmt.Errorf(
			"%s:%d:%d: function %q return type: %w",
			file, line, column, name, err,
		)
	}

	var params []ast.NodeParam
	var paramErr error

	libclang.VisitChildren(cursor, func(child, _ libclang.Cursor) libclang.ChildVisitResult {
		if child.Kind().String() != "ParmDecl" {
			return libclang.ChildVisit_Continue
		}

		paramName := child.Spelling()
		if paramName == "" {
			paramName = fmt.Sprintf("arg%d", len(params))
		}

		paramType, err := cTypeToWick(child.Type())
		if err != nil {
			paramErr = fmt.Errorf("parameter %q: %w", paramName, err)
			return libclang.ChildVisit_Break
		}

		params = append(params, ast.NodeParam{
			Name: paramName,
			Type: &paramType,
		})
		return libclang.ChildVisit_Continue
	})

	if paramErr != nil {
		return ast.NodeExtern{}, fmt.Errorf(
			"%s:%d:%d: function %q: %w",
			file, line, column, name, paramErr,
		)
	}

	returnTypeCopy := returnType
	return ast.NodeExtern{
		Name:       name,
		Params:     &params,
		ReturnType: &returnTypeCopy,
		Pos: types.Position{
			Filename: file,
			Line:     line,
			Column:   column,
		},
	}, nil
}

func cTypeToWick(t libclang.Type) (string, error) {
	pointerDepth := 0

	for {
		t = t.CanonicalType()

		if t.Kind() == libclang.Type_Pointer {
			pointerDepth++
			t = t.PointeeType()
			continue
		}

		base, err := cScalarTypeToWick(t.Kind())
		if err != nil {
			return "", fmt.Errorf("unsupported C type %q: %w", t.Spelling(), err)
		}
		if base == "void" && pointerDepth > 0 {
			base = "i8"
		}

		return strings.Repeat("*", pointerDepth) + base, nil
	}
}

func cScalarTypeToWick(kind libclang.TypeKind) (string, error) {
	switch kind {
	case libclang.Type_Void:
		return "void", nil
	case libclang.Type_Char_S, libclang.Type_Char_U,
		libclang.Type_SChar, libclang.Type_UChar:
		return "i8", nil
	case libclang.Type_Int, libclang.Type_UInt:
		return "i32", nil
	case libclang.Type_LongLong, libclang.Type_ULongLong:
		return "i64", nil
	case libclang.Type_Double:
		return "f64", nil
	default:
		return "", fmt.Errorf("unsupported type kind %s", kind)
	}
}

func externSignature(function *ast.NodeExtern) string {
	var signature strings.Builder
	signature.WriteString(*function.ReturnType)
	signature.WriteByte('(')

	if function.Params != nil {
		for i, param := range *function.Params {
			if i > 0 {
				signature.WriteByte(',')
			}
			signature.WriteString(*param.Type)
		}
	}

	signature.WriteByte(')')
	return signature.String()
}
