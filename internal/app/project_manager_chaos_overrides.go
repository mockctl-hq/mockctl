package app

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mockctl-hq/mockctl/internal/project"
)

func (a *App) ResetState(ctx context.Context, projectName string) error {
	// Task 3.2: Flushes live CRUD data. Since StateStore doesn't yet support prefix deletion, we flush entirely for now.
	// In the future, StateStore should implement ResetProject(projectName).
	return a.stateStore.Reset(ctx)
}

func (a *App) UpdateChaos(ctx context.Context, projectName string, errorRate int, latencyMs int) error {
	return a.UpdateChaosWithStatus(ctx, projectName, errorRate > 0 || latencyMs > 0, errorRate, latencyMs, 500)
}

func (a *App) UpdateChaosWithStatus(ctx context.Context, projectName string, enabled bool, errorRate int, latencyMs int, statusCode int) error {
	engine := a.gateway.GetEngine(projectName)
	if engine == nil {
		return fmt.Errorf("project %s not currently running", projectName)
	}

	if engine.Chaos() != nil {
		engine.Chaos().UpdateConfigWithStatus(ctx, enabled, errorRate, latencyMs, statusCode)
	}
	return nil
}

func (a *App) GetChaos(ctx context.Context, projectName string) (bool, int, int, int, error) {
	engine := a.gateway.GetEngine(projectName)
	if engine == nil {
		return false, 0, 0, 500, fmt.Errorf("project %s not currently running", projectName)
	}
	if engine.Chaos() == nil {
		return false, 0, 0, 500, nil
	}
	enabled, errRate, lat, status := engine.Chaos().Config()
	return enabled, errRate, lat, status, nil
}

func (a *App) GetOverrides(ctx context.Context, projectName string) (map[string]map[int]any, error) {
	projData, err := a.systemStore.GetProject(ctx, projectName)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch project: %w", err)
	}

	var proj project.Project
	if err := json.Unmarshal(projData, &proj); err != nil {
		return nil, fmt.Errorf("failed to parse project: %w", err)
	}

	if proj.Workspace.Overrides == nil {
		proj.Workspace.Overrides = make(map[string]map[int]any)
	}
	return proj.Workspace.Overrides, nil
}

func (a *App) SetEndpointOverride(ctx context.Context, projectName string, path string, status int, overrideBody any) error {
	projData, err := a.systemStore.GetProject(ctx, projectName)
	if err != nil {
		return fmt.Errorf("failed to fetch project: %w", err)
	}

	var proj project.Project
	if err := json.Unmarshal(projData, &proj); err != nil {
		return fmt.Errorf("failed to parse existing project: %w", err)
	}

	if proj.Workspace.Overrides == nil {
		proj.Workspace.Overrides = make(map[string]map[int]any)
	}

	if overrideBody == nil {
		if _, ok := proj.Workspace.Overrides[path]; ok {
			delete(proj.Workspace.Overrides[path], status)
			if len(proj.Workspace.Overrides[path]) == 0 {
				delete(proj.Workspace.Overrides, path)
			}
		}
	} else {
		if _, ok := proj.Workspace.Overrides[path]; !ok {
			proj.Workspace.Overrides[path] = make(map[int]any)
		}
		proj.Workspace.Overrides[path][status] = overrideBody
	}

	newBytes, err := json.Marshal(proj.Workspace.Overrides)
	if err != nil {
		return err
	}
	return a.SetOverrides(ctx, projectName, newBytes)
}
