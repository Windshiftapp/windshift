package cql

import (
	"errors"
	"fmt"
	"strings"
)

type referenceField struct {
	idSQL      string
	nameSQL    string
	parent     bool
	user       bool
	textID     bool
	ignoreCase bool
	bareName   bool
}

func (g *SQLGenerator) resolveReference(field *ASTNode, semantics fieldSemantics) (referenceField, bool) {
	if field == nil || field.Type != NodeIdentifier {
		return referenceField{}, false
	}
	if info, ok := g.lookupCustomFieldInfo(field.Value); ok && info.FieldType == "user" {
		direct, nested := g.referenceExtractExpressionsForInfo(g.customFieldColumn(), info)
		ids := make([]string, 0, 2*len(direct))
		for i := range direct {
			ids = append(ids, nested[i], direct[i])
		}
		return referenceField{
			idSQL: "CAST(COALESCE(" + strings.Join(ids, ", ") + ") AS TEXT)",
			user:  true, textID: true,
		}, true
	}
	ref := referenceField{user: isUserField(g.entityType, field.Value)}
	if !ref.user {
		if g.entityType != EntityTypeItem {
			return referenceField{}, false
		}
		switch strings.ToLower(field.Value) {
		case "team", "teamid", "team_id":
			ref.nameSQL = "(SELECT t.name FROM teams t WHERE t.id = " + g.aliasPrefix + "i.team_id)"
		case "parent", "parentid", "parent_id":
			return referenceField{parent: true, idSQL: "rp.id", nameSQL: "rw.key || '-' || rp.workspace_item_number", ignoreCase: true}, true
		default:
			if semantics.referenceNameField == "" {
				return referenceField{}, false
			}
			ref.nameSQL = g.aliasPrefix + semantics.referenceNameField
			ref.bareName = semantics.bareIdentifierValue
			ref.ignoreCase = semantics.caseInsensitive
		}
	}
	id, _, err := g.mapFieldName(field.Value)
	ref.idSQL = id
	return ref, err == nil
}

func (g *SQLGenerator) matchVisibleParent(predicate string, args []any) (sql string, values []any, err error) {
	scope := "rp.workspace_id = " + g.aliasPrefix + "i.workspace_id"
	if g.itemWorkspaceRelation.Valid() {
		scope = "rp.workspace_id IN (SELECT id FROM " + g.itemWorkspaceRelation.Name() + ")"
	} else if g.itemWorkspaceScoped || g.itemWorkspaceScope != nil {
		if len(g.itemWorkspaceScope) == 0 {
			return "1 = 0", nil, nil
		}
		scope = "rp.workspace_id IN (" + placeholdersForReferences("?", len(g.itemWorkspaceScope)) + ")"
		for _, id := range g.itemWorkspaceScope {
			args = append(args, id)
		}
	}
	return `EXISTS (SELECT 1 FROM items rp JOIN workspaces rw ON rw.id = rp.workspace_id
		WHERE rp.id = ` + g.aliasPrefix + "i.parent_id AND (" + predicate + ") AND " + scope + ")", args, nil
}

func placeholdersForReferences(expr string, count int) string {
	return strings.Repeat(expr+", ", count-1) + expr
}

func (g *SQLGenerator) matchReference(ref referenceField, operator string, values []*ASTNode) (sql string, args []any, err error) {
	if len(values) == 0 {
		return "", nil, errors.New("reference comparison requires a value")
	}
	operator = normalizeCatalogOperator(operator)
	op, join := "IN", " OR "
	switch operator {
	case "=", "IN":
	case "!=", "NOT IN":
		op, join = "NOT IN", " AND "
	case "~":
		if !ref.user || (values[0].Type != NodeIdentifier && values[0].DataType != STRING) {
			return "", nil, errors.New("user contains requires a text value")
		}
		escaped := escapeLikePattern(values[0].Value)
		return ref.userLookup("IN", `LIKE '%' || LOWER(?) || '%' ESCAPE '\'`, false), []any{escaped, escaped, escaped}, nil
	default:
		return "", nil, fmt.Errorf("unsupported reference operator %q", operator)
	}

	var direct []string
	var names []any
	for _, v := range values {
		if v.Type == NodeLiteral && (v.DataType == STRING || v.DataType == IDENTIFIER) ||
			(v.Type == NodeIdentifier && (ref.bareName || ref.user && !g.isFieldReferenceNode(v))) {
			names = append(names, v.Value)
			continue
		}
		valueSQL, valueArgs, err := g.generateNode(v)
		if err != nil {
			return "", nil, err
		}
		if v.Type == NodeIdentifier {
			if right, ok := g.resolveReference(v, fieldSemanticsFor(g.entityType, v.Value)); ok && right.textID {
				valueSQL, valueArgs = right.idSQL, nil
				if !ref.textID {
					ref.idSQL = "CAST(" + ref.idSQL + " AS TEXT)"
				}
			}
		}
		if ref.textID {
			valueSQL = "CAST(" + valueSQL + " AS TEXT)"
		}
		direct = append(direct, valueSQL)
		args = append(args, valueArgs...)
	}
	var clauses []string
	if len(direct) > 0 {
		clauses = append(clauses, referencePredicate(ref.idSQL, operator, strings.Join(direct, ", ")))
	}
	if len(names) > 0 {
		if ref.user {
			lookup := "IN (" + placeholdersForReferences("LOWER(?)", len(names)) + ")"
			clauses = append(clauses, ref.userLookup(op, lookup, true))
			for range 4 {
				args = append(args, names...)
			}
		} else {
			field, placeholder := ref.nameSQL, "?"
			if ref.ignoreCase {
				field, placeholder = "LOWER("+field+")", "LOWER(?)"
			}
			clause := referencePredicate(field, operator, placeholdersForReferences(placeholder, len(names)))
			if ref.parent && op == "IN" {
				clause, names = withItemNumbers("rp.workspace_item_number", clause, names)
			}
			clauses = append(clauses, clause)
			args = append(args, names...)
		}
	}
	sql = strings.Join(clauses, join)
	if ref.parent {
		return g.matchVisibleParent(sql, args)
	}
	if len(clauses) > 1 {
		sql = "(" + sql + ")"
	}
	return sql, args, nil
}

func referencePredicate(field, operator, operands string) string {
	if operator == "IN" || operator == "NOT IN" {
		operands = "(" + operands + ")"
	}
	return field + " " + operator + " " + operands
}

func (ref referenceField) userLookup(operator, match string, groups bool) string {
	id, member := "u.id", "gm.user_id"
	if ref.textID {
		id, member = "CAST(u.id AS TEXT)", "CAST(gm.user_id AS TEXT)"
	}
	query := "SELECT " + id + " FROM users u WHERE LOWER(u.username) " + match +
		" OR LOWER(u.email) " + match + " OR LOWER(TRIM(u.first_name || ' ' || u.last_name)) " + match
	if groups {
		query = "SELECT " + member + " FROM group_members gm JOIN groups g ON gm.group_id = g.id WHERE LOWER(g.name) " + match + " UNION " + query
	}
	return "(" + ref.idSQL + " IS NOT NULL AND " + ref.idSQL + " " + operator + " (" + query + "))"
}
