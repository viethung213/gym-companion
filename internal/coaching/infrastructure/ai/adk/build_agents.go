package adk

import (
	"context"
	"fmt"
	"os"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/config"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/workflow"
	"google.golang.org/genai"
)

// coachModel is the Gemini model both the generator and the reviewer run on.
const coachModel = "gemini-3.5-flash-lite"

type adkDeps struct {
	searchTool  tool.Tool
	prTool      tool.Tool
	clarifyTool tool.Tool
	replaceTool tool.Tool
	scaleTool   tool.Tool
	shiftTool   tool.Tool
	injurySkill tool.Toolset
}

func buildADKDeps(ctx context.Context, catalog port.ExerciseCatalogReader, _ port.WorkoutSessionReader) (*adkDeps, error) {
	searchTool, err := makeSearchExercisesTool(catalog)
	if err != nil {
		return nil, fmt.Errorf("make search tool: %w", err)
	}

	clarifyTool, err := makeAskClarifyingQuestionTool()
	if err != nil {
		return nil, fmt.Errorf("make clarify tool: %w", err)
	}

	replaceTool, err := makeReplaceInjuredExercisesTool(catalog)
	if err != nil {
		return nil, fmt.Errorf("make replace injured tool: %w", err)
	}

	scaleTool, err := makeScaleVolumeIntensityTool()
	if err != nil {
		return nil, fmt.Errorf("make scale volume tool: %w", err)
	}

	shiftTool, err := makeShiftSessionSlotsTool()
	if err != nil {
		return nil, fmt.Errorf("make shift slots tool: %w", err)
	}

	injurySkill, err := makeInjuryRecoverySkillToolset(ctx)
	if err != nil {
		return nil, fmt.Errorf("make injury skill: %w", err)
	}

	return &adkDeps{
		searchTool:  searchTool,
		clarifyTool: clarifyTool,
		replaceTool: replaceTool,
		scaleTool:   scaleTool,
		shiftTool:   shiftTool,
		injurySkill: injurySkill,
	}, nil
}

func (c *CoachingContextAgent) buildLLMNodes(_ context.Context, geminiModel model.LLM, _ *adkDeps) error {
	generatorInstruction, err := os.ReadFile("internal/coaching/infrastructure/ai/adk/prompts/generator.txt")
	if err != nil {
		return fmt.Errorf("read generator prompt: %w", err)
	}

	coachingCfg := config.LoadConfig()
	maxGeneratorTokens := int32(coachingCfg.MaxOutputTokens)
	maxReviewerTokens := int32(4096)
	if maxReviewerTokens > maxGeneratorTokens {
		maxReviewerTokens = maxGeneratorTokens
	}

	// Two generators share the prompt and differ in the output schema: a
	// whole roadmap must hold exactly weeks 1 to 4, a rewrite only the
	// sessions it changes.
	newGenerator := func(name string, wholeRoadmap bool) (*workflow.AgentNode, error) {
		generatorAgent, newErr := llmagent.New(llmagent.Config{
			Name:        name,
			Description: "Fitness expert generator agent generating structured roadmaps.",
			Model:       geminiModel,
			Instruction: string(generatorInstruction),
			Tools:       nil,
			Toolsets:    nil,
			OutputKey:   "generated_plan_text",
			// Structured output on the model call, not ADK's OutputSchema:
			// that turns the node's output into a map, and the parse node
			// reads the plan as text. The plan is still always well-formed
			// JSON with only the fields the backend reads. The ad-hoc agent
			// below keeps free text: Gemini does not combine a response schema
			// with its search tool.
			GenerateContentConfig: &genai.GenerateContentConfig{
				MaxOutputTokens:  maxGeneratorTokens,
				ResponseMIMEType: "application/json",
				ResponseSchema:   buildGeneratedPlanSchema(wholeRoadmap),
			},
			BeforeModelCallbacks: beforeModelCallbacks(name, validateInputSafety),
			AfterModelCallbacks:  afterModelCallbacks(name),
			BeforeToolCallbacks:  []llmagent.BeforeToolCallback{validateToolExecution},
		})
		if newErr != nil {
			return nil, fmt.Errorf("new %s: %w", name, newErr)
		}
		node, nodeErr := workflow.NewAgentNode(generatorAgent, workflow.NodeConfig{})
		if nodeErr != nil {
			return nil, fmt.Errorf("new %s node: %w", name, nodeErr)
		}
		return node, nil
	}
	generatorNode, err := newGenerator("CoachGeneratorAgent", false)
	if err != nil {
		return err
	}
	roadmapGeneratorNode, err := newGenerator("CoachRoadmapGeneratorAgent", true)
	if err != nil {
		return err
	}

	searchTool, err := makeSearchExercisesTool(c.catalog)
	if err != nil {
		return fmt.Errorf("make adhoc search_exercises tool: %w", err)
	}

	const adhocToolInstruction = `

AD-HOC SESSION TOOL GUIDANCE (Flow = SUGGEST_AD_HOC_SESSION):
- ALWAYS read and follow adhoc_hint.free_text (in ANY language, including Vietnamese and English)
  as the PRIMARY source of user intent for target muscle groups, cardio/running, and stretching/cool-down.
- Prioritize adhoc_hint.free_text and adhoc_hint.muscle_groups over recent-session avoidance:
  if the user explicitly requests a recently trained muscle group, still program it with reduced volume/intensity.
- You have access to tool: search_exercises. Use pre-fetched muscle_prs in context to calibrate target_weight_kg.
- Think through the user's request first, then check pre-fetched available_exercises in context.
  If available_exercises already contains matching or similar exercises, use them directly and DO NOT call search_exercises.
- ONLY call search_exercises (with muscle group and equipment codes) when available_exercises has ZERO suitable
  or similar exercises for a requested category — never fall back to unrelated groups. Respect active injuries and equipment.
- Always provide a concise, specific non-empty reasoning explaining how the selected exercises match the user's request.
- Still return the final output strictly in the required JSON schema.`

	adhocGeneratorAgent, err := llmagent.New(llmagent.Config{
		Name:        "CoachAdHocGeneratorAgent",
		Description: "Fitness expert generator agent for ad-hoc single sessions with tool support.",
		Model:       geminiModel,
		Instruction: string(generatorInstruction) + adhocToolInstruction,
		Tools:       []tool.Tool{searchTool},
		Toolsets:    nil,
		OutputKey:   "generated_plan_text",
		GenerateContentConfig: &genai.GenerateContentConfig{
			MaxOutputTokens: maxGeneratorTokens,
		},
		BeforeModelCallbacks: beforeModelCallbacks("CoachAdHocGeneratorAgent", validateInputSafety),
		AfterModelCallbacks:  afterModelCallbacks("CoachAdHocGeneratorAgent"),
		BeforeToolCallbacks:  []llmagent.BeforeToolCallback{validateToolExecution},
	})
	if err != nil {
		return fmt.Errorf("new adhoc generator agent: %w", err)
	}

	adhocGeneratorNode, err := workflow.NewAgentNode(adhocGeneratorAgent, workflow.NodeConfig{})
	if err != nil {
		return fmt.Errorf("new adhoc generator node: %w", err)
	}
	c.adhocGeneratorNode = adhocGeneratorNode

	reviewerInstruction, err := os.ReadFile("internal/coaching/infrastructure/ai/adk/prompts/evaluator.txt")
	if err != nil {
		return fmt.Errorf("read reviewer prompt: %w", err)
	}

	// No tools: a reviewer that could call search_exercises would start
	// proposing replacements, which is the generator's job.
	reviewerAgent, err := llmagent.New(llmagent.Config{
		Name:         "CoachReviewerAgent",
		Description:  "Scores a validated plan against the athlete's context and returns actionable feedback.",
		Model:        geminiModel,
		Instruction:  string(reviewerInstruction),
		OutputSchema: buildPlanReviewSchema(),
		GenerateContentConfig: &genai.GenerateContentConfig{
			MaxOutputTokens: maxReviewerTokens,
		},
		BeforeModelCallbacks: beforeModelCallbacks("CoachReviewerAgent"),
		AfterModelCallbacks:  afterModelCallbacks("CoachReviewerAgent"),
	})
	if err != nil {
		return fmt.Errorf("new reviewer agent: %w", err)
	}

	reviewerNode, err := workflow.NewAgentNode(reviewerAgent, workflow.NodeConfig{})
	if err != nil {
		return fmt.Errorf("new reviewer node: %w", err)
	}

	c.generatorNode = generatorNode
	c.roadmapGeneratorNode = roadmapGeneratorNode
	c.reviewerNode = reviewerNode
	return nil
}

// buildPlanReviewSchema mirrors PlanReview. There is deliberately no plan
// field: the schema is what makes "review only, never rewrite" structural
// rather than a request the model may ignore.
func buildPlanReviewSchema() *genai.Schema {
	return &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"approved":   {Type: genai.TypeBoolean},
			"score":      {Type: genai.TypeInteger},
			"confidence": {Type: genai.TypeNumber},
			// Must-fix only. Notes exists so praise has somewhere to go that is
			// not a "fix", which would pass validation while telling the
			// generator nothing to do.
			"feedback": {
				Type: genai.TypeArray,
				Items: &genai.Schema{
					Type: genai.TypeObject,
					Properties: map[string]*genai.Schema{
						"area":   {Type: genai.TypeString},
						"detail": {Type: genai.TypeString},
						"fix":    {Type: genai.TypeString},
					},
					Required: []string{"area", "detail", "fix"},
				},
			},
			"notes": {
				Type:  genai.TypeArray,
				Items: &genai.Schema{Type: genai.TypeString},
			},
			// One entry per item the previous round asked for. Evidence is
			// required either way: "applied" without a location is a claim.
			"previous_feedback": {
				Type: genai.TypeArray,
				Items: &genai.Schema{
					Type: genai.TypeObject,
					Properties: map[string]*genai.Schema{
						"area":     {Type: genai.TypeString},
						"applied":  {Type: genai.TypeBoolean},
						"evidence": {Type: genai.TypeString},
					},
					Required: []string{"area", "applied", "evidence"},
				},
			},
		},
		Required: []string{"approved", "score", "confidence"},
	}
}

// It creates the gemini model, all tools, LLM nodes, shared nodes, and workflow agents.
func (c *CoachingContextAgent) build(ctx context.Context, usage port.ModelUsageRecorder) error {
	// Pinned rather than an alias: "gemini-flash-latest" silently moved to
	// gemini-3.6-flash, and a model change that nobody chose is a model change
	// nobody measured.
	geminiModel, err := NewFallbackLLMFromEnv(ctx, usage)
	if err != nil {
		return fmt.Errorf("new fallback gemini model: %w", err)
	}
	c.llm = geminiModel

	deps, err := buildADKDeps(ctx, c.catalog, c.sessionReader)
	if err != nil {
		return err
	}

	if err := c.buildLLMNodes(ctx, geminiModel, deps); err != nil {
		return err
	}

	c.buildNodes()

	return c.buildWorkflowAgents(ctx)
}

func (c *CoachingContextAgent) buildWorkflowAgents(ctx context.Context) error {
	var err error

	c.initRoadmapWorkflowAgent, err = c.buildInitWorkflowAgent(ctx)
	if err != nil {
		return fmt.Errorf("build init workflow agent: %w", err)
	}

	c.suggestAdHocAgent, err = c.buildSuggestAdHocAgent(ctx)
	if err != nil {
		return fmt.Errorf("build suggest adhoc agent: %w", err)
	}

	c.regeneratePendingAgent, err = c.buildRegeneratePendingAgent(ctx)
	if err != nil {
		return fmt.Errorf("build regenerate agent: %w", err)
	}

	c.adaptiveCycleAgent, err = c.buildAdaptiveCycleAgent(ctx)
	if err != nil {
		return fmt.Errorf("build adaptive agent: %w", err)
	}

	return nil
}
