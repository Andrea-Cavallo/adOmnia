package java

import "strings"

// xmlAttributeEscaper escapes a value for a double-quoted XML attribute in the
// server descriptors adOmnia writes (Tomcat context, WildFly deployment).
var xmlAttributeEscaper = strings.NewReplacer(
	"&", "&amp;",
	"<", "&lt;",
	">", "&gt;",
	`"`, "&quot;",
	"'", "&apos;",
)

func xmlAttribute(value string) string { return xmlAttributeEscaper.Replace(value) }
