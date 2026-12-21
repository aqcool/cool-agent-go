package main

import _ "embed"

var (
	//go:embed assets/director_instruction.txt
	sbtiLogicInstructionText string
	//go:embed assets/renderer_instruction.txt
	sbtiRenderInstructionText string
	//go:embed assets/director_output_schema.json
	directorOutputSchemaText string
	//go:embed assets/type_profiles.json
	sbtiTypeProfilesText string
)
