package k6

import (
	"fmt"
	"net/url"
	"strings"
)

// ValidateTargets checks every referenced request URL. Errors intentionally omit the
// resolved target because template resolution can expose secret values.
func ValidateTargets(plan Plan) error {
	for _, scenario := range plan.Test.Scenarios {
		for index, step := range scenario.Steps {
			request, exists := plan.Requests[step.RequestID]
			if !exists {
				continue
			}
			target := strings.TrimSpace(plan.RequestTarget(request))
			if strings.Contains(target, "{{") {
				if strings.HasPrefix(target, "{{") || strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
					continue
				}
			}
			parsed, err := url.Parse(target)
			if err != nil || parsed.Hostname() == "" || (strings.ToLower(parsed.Scheme) != "http" && strings.ToLower(parsed.Scheme) != "https") {
				return fmt.Errorf("Step %d needs a valid http:// or https:// URL. Open its request and correct the URL before running the load test.", index+1)
			}
		}
	}
	return nil
}
