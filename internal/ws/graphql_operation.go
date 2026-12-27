package ws

import "github.com/Andrea-Cavallo/adOmnia/internal/graphql"

func graphqlOperationKind(body string) string {
	return graphql.OperationKind(body)
}
