package storeypole

import (
	"cmp"
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

type enumMember struct {
	name  string
	value int64
	pos   token.Pos
}

type enumDefinition struct {
	pkgPath string
	name    string
	bits    int
	members []enumMember
}

func namedGoType(name string) bool {
	return len(name) > 0 && token.IsIdentifier(name) && token.IsExported(name)
}

func packageEnums(pkg *types.Package) map[string]*enumDefinition {
	enums := make(map[string]*enumDefinition)
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		object, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || !namedGoType(name) {
			continue
		}
		if named, ok := object.Type().(*types.Named); ok {
			if sort, bits := scalarType(named); sort == integer && bits != 0 {
				enums[name] = &enumDefinition{pkgPath: pkg.Path(), name: name, bits: bits}
			}
		}
	}
	collectEnumMembers(pkg, enums)
	for _, enum := range enums {
		slices.SortFunc(enum.members, func(a, b enumMember) int { return cmp.Compare(a.pos, b.pos) })
	}
	return enums
}

func collectEnumMembers(pkg *types.Package, enums map[string]*enumDefinition) {
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		member, ok := scope.Lookup(name).(*types.Const)
		if !ok {
			continue
		}
		named, ok := member.Type().(*types.Named)
		if !ok || named.Obj().Pkg() != pkg {
			continue
		}
		enum := enums[named.Obj().Name()]
		if enum == nil {
			continue
		}
		if value, valid := constant.Int64Val(member.Val()); valid {
			enum.members = append(enum.members, enumMember{name: name, value: value, pos: member.Pos()})
		}
	}
}

func (enum *enumDefinition) valid() bool {
	if enum == nil || len(enum.members) == 0 {
		return false
	}
	seen := make(map[int64]bool)
	for _, member := range enum.members {
		if seen[member.value] {
			return false
		}
		seen[member.value] = true
	}
	return true
}

func (enum *enumDefinition) member(name string) (enumMember, bool) {
	if enum != nil {
		for _, member := range enum.members {
			if member.name == name {
				return member, true
			}
		}
	}
	return enumMember{}, false
}

func (enum *enumDefinition) nameOf(value int64) string {
	for _, member := range enum.members {
		if member.value == value {
			return member.name
		}
	}
	return ""
}

func (enum *enumDefinition) domain(code string) string {
	choices := make([]string, 0, len(enum.members))
	for _, member := range enum.members {
		choices = append(choices, app("=", code, enumCode(member.value)))
	}
	return disjunction(choices...)
}

func (enum *enumDefinition) tag(code string) string {
	// Use -1 for values outside the declared domain. The proof also checks
	// domain membership for enum parameters and returns.
	result := "(- 1)"
	for i := len(enum.members) - 1; i >= 0; i-- {
		test := app("=", code, enumCode(enum.members[i].value))
		result = app("ite", test, strconv.Itoa(i), result)
	}
	return result
}

func enumCode(value int64) string {
	return integerCode(strconv.FormatInt(value, 10))
}

func (fn function) hasNamedTypes() bool {
	for _, param := range fn.params {
		if namedGoType(param.goType) || param.mut {
			return true
		}
	}
	return namedGoType(fn.result)
}

func (fn function) typedNamedCheck() error {
	for _, param := range fn.params {
		if param.mut {
			if fn.records[strings.TrimPrefix(param.goType, "*")] == nil {
				return fmt.Errorf("mut parameter %s requires a supported Go record", param.name)
			}
		}
		if namedGoType(param.goType) && fn.records[param.goType] == nil && !fn.enums[param.goType].valid() {
			return fmt.Errorf("parameter %s requires a supported Go record or a signed enum with distinct declared members", param.name)
		}
	}
	if namedGoType(fn.result) && fn.records[fn.result] == nil && !fn.enums[fn.result].valid() {
		return fmt.Errorf("return type %s requires a supported Go record or a signed enum with distinct declared members", fn.result)
	}
	if err := fn.checkEnumExamples(); err != nil {
		return err
	}
	return validateContracts(fn)
}

func (fn function) checkEnumExamples() error {
	for _, row := range fn.rows {
		_, types := tableColumns(fn)
		for i, kind := range types {
			if namedGoType(kind) && fn.records[kind] == nil {
				if _, ok := fn.enums[kind].member(row.values[i]); !ok {
					return fmt.Errorf("line %d: unknown %s member %s", row.line, kind, row.values[i])
				}
			}
		}
	}
	return nil
}
