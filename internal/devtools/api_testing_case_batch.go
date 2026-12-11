package devtools

import (
	"context"
	"fmt"
	"net/url"
	"slices"
)

const apiTestCaseBatchPath = "/api/api-testing/mcp/case-batch"

func (s *ToolService) prepareTestCaseBatch(ctx context.Context, t *AccessToken, args map[string]any, a *PlatformAction) error {
	service, env := stringArg(args, "service"), stringArg(args, "environment")
	if service != "" {
		if err := testingAccess(t, service, env); err != nil {
			return err
		}
	} else {
		if err := scenarioAccess(t, env, nil); err != nil {
			return err
		}
		a.TestingScenario = true
		cases, _ := args["cases"].([]any)
		for i, raw := range cases {
			services, err := scenarioCaseServices(mapValue(raw))
			if err != nil {
				return fmt.Errorf("第 %d 条用例：%w", i+1, err)
			}
			a.TestingServices = append(a.TestingServices, services...)
		}
		slices.Sort(a.TestingServices)
		a.TestingServices = slices.Compact(a.TestingServices)
		if err := scenarioAccess(t, env, a.TestingServices); err != nil {
			return err
		}
	}
	a.Query = url.Values{"environment": {env}, "service": {service}}
	a.Path = apiTestCaseBatchPath
	a.Body = map[string]any{"cases": cloneJSON(args["cases"])}
	preview, digest, err := s.previewTestCaseBatch(ctx, t, a)
	if err != nil {
		return err
	}
	if a.TestingScenario {
		services, _ := preview["services"].([]any)
		if len(services) != len(a.TestingServices) {
			return fmt.Errorf("平台校验后的应用范围已变化")
		}
		for i, service := range services {
			if service != a.TestingServices[i] {
				return fmt.Errorf("平台校验后的应用范围已变化")
			}
		}
	}
	a.Preview = preview
	a.Baseline = digest
	a.Body["digest"] = digest
	return nil
}

func (s *ToolService) previewTestCaseBatch(ctx context.Context, t *AccessToken, a *PlatformAction) (map[string]any, string, error) {
	value, err := s.platformRequest(ctx, t, "POST", apiTestCaseBatchPath+"/preview", a.Query, map[string]any{"cases": a.Body["cases"]})
	if err != nil {
		return nil, "", err
	}
	preview := mapValue(value)
	digest := stringArg(preview, "digest")
	if digest == "" {
		return nil, "", fmt.Errorf("未返回整批用例预览摘要")
	}
	return preview, digest, nil
}
