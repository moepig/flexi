package ruleset

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const maxDurationSeconds = math.MaxInt64 / int64(time.Second)

// Validate performs semantic checks beyond JSON well-formedness.
func (rs *RuleSet) Validate() error {
	// ruleLanguageVersion is required and the only supported value is "1.0"
	// (FlexMatch rule set property definitions).
	switch rs.RuleLanguageVersion {
	case "1.0":
	case "":
		return fmt.Errorf("%w: ruleLanguageVersion is required", ErrInvalidRuleSet)
	default:
		return fmt.Errorf("%w: unsupported ruleLanguageVersion %q (want \"1.0\")", ErrInvalidRuleSet, rs.RuleLanguageVersion)
	}

	if len(rs.Teams) == 0 {
		return fmt.Errorf("%w: at least one team is required", ErrInvalidRuleSet)
	}

	teamNames := make(map[string]int, len(rs.Teams))
	for i, t := range rs.Teams {
		if t.Name == "" {
			return fmt.Errorf("%w: teams[%d].name is required", ErrInvalidRuleSet, i)
		}
		if t.Quantity < 0 || (t.quantitySet && t.Quantity == 0) {
			return fmt.Errorf("%w: team %q quantity must be positive when specified", ErrInvalidRuleSet, t.Name)
		}
		for _, name := range append([]string{t.Name}, ExpandedTeamNames(t)...) {
			if owner, dup := teamNames[name]; dup && owner != i {
				return fmt.Errorf("%w: team name %q from %q conflicts with %q", ErrInvalidRuleSet, name, t.Name, rs.Teams[owner].Name)
			}
			teamNames[name] = i
		}
		if t.MaxPlayers <= 0 {
			return fmt.Errorf("%w: team %q maxPlayers must be > 0", ErrInvalidRuleSet, t.Name)
		}
		if t.MinPlayers < 0 || t.MinPlayers > t.MaxPlayers {
			return fmt.Errorf("%w: team %q minPlayers out of range", ErrInvalidRuleSet, t.Name)
		}
	}

	attrNames := make(map[string]string, len(rs.PlayerAttributes))
	for i, pa := range rs.PlayerAttributes {
		if pa.Name == "" {
			return fmt.Errorf("%w: playerAttributes[%d].name is required", ErrInvalidRuleSet, i)
		}
		switch pa.Type {
		case "string", "number", "string_list", "string_number_map":
		default:
			return fmt.Errorf("%w: playerAttributes[%d] unknown type %q", ErrInvalidRuleSet, i, pa.Type)
		}
		if _, dup := attrNames[pa.Name]; dup {
			return fmt.Errorf("%w: duplicate playerAttribute %q", ErrInvalidRuleSet, pa.Name)
		}
		attrNames[pa.Name] = pa.Type
	}

	switch rs.Algorithm.Strategy {
	case "", "exhaustiveSearch", "balanced":
	default:
		return fmt.Errorf("%w: unknown algorithm.strategy %q", ErrInvalidRuleSet, rs.Algorithm.Strategy)
	}
	switch rs.Algorithm.BatchingPreference {
	case "", "random", "sorted", "largestPopulation", "fastestRegion":
	default:
		return fmt.Errorf("%w: unknown algorithm.batchingPreference %q", ErrInvalidRuleSet, rs.Algorithm.BatchingPreference)
	}
	// Cross-check strategy and batchingPreference compatibility.
	switch rs.Algorithm.BatchingPreference {
	case "random", "sorted":
		if rs.Algorithm.Strategy == "balanced" {
			return fmt.Errorf("%w: batchingPreference %q requires exhaustiveSearch strategy", ErrInvalidRuleSet, rs.Algorithm.BatchingPreference)
		}
	case "largestPopulation", "fastestRegion":
		if rs.Algorithm.Strategy != "balanced" {
			return fmt.Errorf("%w: batchingPreference %q requires balanced strategy", ErrInvalidRuleSet, rs.Algorithm.BatchingPreference)
		}
	}
	if rs.Algorithm.BatchingPreference == "sorted" && len(rs.Algorithm.SortByAttributes) == 0 {
		return fmt.Errorf("%w: batchingPreference \"sorted\" requires sortByAttributes", ErrInvalidRuleSet)
	}
	if rs.Algorithm.Strategy == "balanced" {
		if rs.Algorithm.BalancedAttribute == "" {
			return fmt.Errorf("%w: balanced strategy requires balancedAttribute", ErrInvalidRuleSet)
		}
		// balancedAttribute must reference a declared player attribute of type
		// number (FlexMatch rule set property definitions).
		switch t, ok := attrNames[rs.Algorithm.BalancedAttribute]; {
		case !ok:
			return fmt.Errorf("%w: balancedAttribute %q is not a declared playerAttribute", ErrInvalidRuleSet, rs.Algorithm.BalancedAttribute)
		case t != "number":
			return fmt.Errorf("%w: balancedAttribute %q must be a number attribute, got %q", ErrInvalidRuleSet, rs.Algorithm.BalancedAttribute, t)
		}
	}
	// Every value is accepted on every strategy. FlexMatch describes
	// backfillPriority as "only used when pre-sorting with the exhaustive search
	// strategy" — the same wording it gives sortByAttributes, and unlike the
	// "Valid only with strategy = ..." it attaches to each batchingPreference
	// value. The balanced strategy therefore ignores the property rather than
	// rejecting it; see algorithm.backfillAttempts.
	switch rs.Algorithm.BackfillPriority {
	case "", "normal", "low", "high":
	default:
		return fmt.Errorf("%w: unknown algorithm.backfillPriority %q", ErrInvalidRuleSet, rs.Algorithm.BackfillPriority)
	}
	switch rs.Algorithm.ExpansionAgeSelection {
	case "", "newest", "oldest":
	default:
		return fmt.Errorf("%w: unknown algorithm.expansionAgeSelection %q", ErrInvalidRuleSet, rs.Algorithm.ExpansionAgeSelection)
	}

	ruleNames := make(map[string]RuleType, len(rs.Rules))
	for i, r := range rs.Rules {
		if r.Name == "" {
			return fmt.Errorf("%w: rules[%d].name is required", ErrInvalidRuleSet, i)
		}
		if _, dup := ruleNames[r.Name]; dup {
			return fmt.Errorf("%w: duplicate rule %q", ErrInvalidRuleSet, r.Name)
		}
		ruleNames[r.Name] = r.Type
		if err := validateRule(&r); err != nil {
			return fmt.Errorf("%w: rule %q: %v", ErrInvalidRuleSet, r.Name, err)
		}
	}

	for i, r := range rs.Rules {
		if r.Type != RuleCompound {
			continue
		}
		if r.Statement == "" {
			return fmt.Errorf("%w: rules[%d] compound requires statement", ErrInvalidRuleSet, i)
		}
		node, err := ParseCompound(r.Statement)
		if err != nil {
			return fmt.Errorf("%w: rule %q invalid statement: %v", ErrInvalidRuleSet, r.Name, err)
		}
		for _, child := range node.RuleNames() {
			ct, ok := ruleNames[child]
			if !ok {
				return fmt.Errorf("%w: rule %q references unknown rule %q", ErrInvalidRuleSet, r.Name, child)
			}
			if ct == RuleBatchDistance {
				return fmt.Errorf("%w: rule %q cannot reference batchDistance rule %q", ErrInvalidRuleSet, r.Name, child)
			}
		}
	}

	if rs.AcceptanceTimeoutSeconds < 0 || int64(rs.AcceptanceTimeoutSeconds) > maxDurationSeconds {
		return fmt.Errorf("%w: acceptanceTimeoutSeconds must be between 0 and %d", ErrInvalidRuleSet, maxDurationSeconds)
	}

	if rs.RequestTimeoutSeconds < 0 || int64(rs.RequestTimeoutSeconds) > maxDurationSeconds {
		return fmt.Errorf("%w: requestTimeoutSeconds must be between 0 and %d", ErrInvalidRuleSet, maxDurationSeconds)
	}

	for i, exp := range rs.Expansions {
		if exp.Target == "" {
			return fmt.Errorf("%w: expansions[%d].target is required", ErrInvalidRuleSet, i)
		}
		if !strings.HasPrefix(exp.Target, "rules[") && !strings.HasPrefix(exp.Target, "teams[") && !strings.HasPrefix(exp.Target, "algorithm.") {
			return fmt.Errorf("%w: expansions[%d].target %q must reference rules[name].field, teams[name].field, or algorithm.field", ErrInvalidRuleSet, i, exp.Target)
		}
		if len(exp.Steps) == 0 {
			return fmt.Errorf("%w: expansions[%d] has no steps", ErrInvalidRuleSet, i)
		}
		for j, step := range exp.Steps {
			if step.WaitTimeSeconds < 0 || int64(step.WaitTimeSeconds) > maxDurationSeconds {
				return fmt.Errorf("%w: expansions[%d].steps[%d] waitTimeSeconds must be between 0 and %d", ErrInvalidRuleSet, i, j, maxDurationSeconds)
			}
			if j > 0 && step.WaitTimeSeconds < exp.Steps[j-1].WaitTimeSeconds {
				return fmt.Errorf("%w: expansions[%d].steps must be ordered by waitTimeSeconds", ErrInvalidRuleSet, i)
			}
		}
	}

	return nil
}

func validateRule(r *Rule) error {
	switch r.Type {
	case RuleComparison:
		if len(r.Measurements) == 0 {
			return fmt.Errorf("comparison requires measurements")
		}
		switch r.Operation {
		case "=", "!=", "<", "<=", ">", ">=":
		default:
			return fmt.Errorf("comparison unknown operation %q", r.Operation)
		}
		// Without a referenceValue, comparison uses the "compare across players"
		// form, which FlexMatch restricts to the = and != operations.
		if len(r.ReferenceValue) == 0 && r.Operation != "=" && r.Operation != "!=" {
			return fmt.Errorf("comparison operation %q requires referenceValue", r.Operation)
		}
		if err := validatePartyAggregation(r); err != nil {
			return err
		}
	case RuleDistance:
		if len(r.Measurements) == 0 {
			return fmt.Errorf("distance requires measurements")
		}
		if r.MaxDistance == nil && r.MinDistance == nil {
			return fmt.Errorf("distance requires maxDistance or minDistance")
		}
		if err := validatePartyAggregation(r); err != nil {
			return err
		}
	case RuleAbsoluteSort, RuleDistanceSort:
		switch r.SortDirection {
		case "ascending", "descending":
		default:
			return fmt.Errorf("%s unknown sortDirection %q", r.Type, r.SortDirection)
		}
		if r.SortAttribute == "" {
			return fmt.Errorf("%s requires sortAttribute", r.Type)
		}
		switch r.MapKey {
		case "", "minValue", "maxValue":
		default:
			return fmt.Errorf("%s unknown mapKey %q", r.Type, r.MapKey)
		}
		if err := validatePartyAggregation(r); err != nil {
			return err
		}
	case RuleBatchDistance:
		if r.BatchAttribute == "" {
			return fmt.Errorf("batchDistance requires batchAttribute")
		}
		// FlexMatch batchDistance supports only maxDistance (plus batchAttribute
		// and partyAggregation); minDistance is a distance-rule property.
		if r.MinDistance != nil {
			return fmt.Errorf("batchDistance does not support minDistance")
		}
		if err := validatePartyAggregation(r); err != nil {
			return err
		}
	case RuleCollection:
		if r.MinCount != nil && *r.MinCount < 0 {
			return fmt.Errorf("collection minCount must be >= 0")
		}
		if r.MaxCount != nil && *r.MaxCount < 0 {
			return fmt.Errorf("collection maxCount must be >= 0")
		}
		if r.MinCount != nil && r.MaxCount != nil && *r.MinCount > *r.MaxCount {
			return fmt.Errorf("collection minCount exceeds maxCount")
		}
		if len(r.Measurements) == 0 {
			return fmt.Errorf("collection requires measurements")
		}
		switch r.Operation {
		case "contains", "not_contains", "reference_intersection_count":
			// These operations compare the measurement against a reference value.
			if len(r.ReferenceValue) == 0 {
				return fmt.Errorf("collection operation %q requires referenceValue", r.Operation)
			}
		case "intersection":
			// intersection counts values shared across players and takes no
			// referenceValue (see FlexMatch "SharedMode" example).
		default:
			return fmt.Errorf("collection unknown operation %q", r.Operation)
		}
		switch r.PartyAggregation {
		case "", "union", "intersection":
		default:
			return fmt.Errorf("collection unknown partyAggregation %q (want union|intersection)", r.PartyAggregation)
		}
	case RuleLatency:
		if r.MaxLatency == nil {
			return fmt.Errorf("latency requires maxLatency")
		}
		if r.DistanceReference != "" {
			switch r.DistanceReference {
			case "min", "avg":
			default:
				return fmt.Errorf("latency unknown distanceReference %q (want min|avg)", r.DistanceReference)
			}
			if r.MaxDistance == nil {
				return fmt.Errorf("latency distanceReference requires maxDistance")
			}
		}
		if err := validatePartyAggregation(r); err != nil {
			return err
		}
	case RuleCompound:
		// validated at the top level once all rule names are known
	default:
		return fmt.Errorf("unknown rule type %q", r.Type)
	}
	return nil
}

// validatePartyAggregation checks the min|max|avg form used by all rule types
// except collection (which uses union|intersection).
func validatePartyAggregation(r *Rule) error {
	switch r.PartyAggregation {
	case "", "min", "max", "avg":
		return nil
	}
	return fmt.Errorf("%s unknown partyAggregation %q (want min|max|avg)", r.Type, r.PartyAggregation)
}
