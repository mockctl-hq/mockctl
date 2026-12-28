package runtime

// SetStrictValidation updates strict schema validation mode on all existing engines
// and stores the default for newly added engines.
func (g *ProjectGateway) SetStrictValidation(enabled bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.strictValidation = enabled
	for _, engine := range g.engines {
		if engine != nil {
			engine.SetStrictValidation(enabled)
		}
	}
	if g.defaultEngine != nil {
		g.defaultEngine.SetStrictValidation(enabled)
	}
}

// StrictValidationEnabled reports whether strict schema validation is enabled on the gateway.
func (g *ProjectGateway) StrictValidationEnabled() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.strictValidation
}

// SetLenientBasePath configures dual-route mounting at both spec base path prefix and root.
func (g *ProjectGateway) SetLenientBasePath(enabled bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.lenientBasePath = enabled
}

// LenientBasePathEnabled reports whether lenient base path routing is enabled.
func (g *ProjectGateway) LenientBasePathEnabled() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.lenientBasePath
}

// SetValidateMutations updates stateful mutation schema validation on all engines.
func (g *ProjectGateway) SetValidateMutations(enabled bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.validateMutations = enabled
	for _, engine := range g.engines {
		if engine != nil {
			engine.SetValidateMutations(enabled)
		}
	}
	if g.defaultEngine != nil {
		g.defaultEngine.SetValidateMutations(enabled)
	}
}

// ValidateMutationsEnabled reports whether stateful mutation schema validation is enabled.
func (g *ProjectGateway) ValidateMutationsEnabled() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.validateMutations
}
