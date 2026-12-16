// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package evidencecleanup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/complytime/complyctl/internal/reportpublication"
)

func TestMarkdownMembership_QuotedYAMLExamplesRemainPublishable(t *testing.T) {
	workspace := t.TempDir()
	requirePreviewSupport(t, workspace)
	evaluation := addGroupEvaluation(t, workspace, "opa", "linked", groupOldStart)
	eval := fixtureEvaluator("policy", "target", filepath.Join(evaluation, "first.json"))
	logPath, err := eval.Write(t.TempDir(), "json")
	require.NoError(t, err)
	log, err := os.ReadFile(logPath)
	require.NoError(t, err)

	// Both examples use the same fence; each opener must pair with its own closer.
	firstExample := markdownLogStart + "example: true" + markdownLogEnd
	secondExample := markdownLogStart + "metadata:\n  name: sample" + markdownLogEnd
	incomplete := markdownLogStart + "unfinished quoted findings\n"
	content := []byte(incomplete + "\n" + firstExample + "\n" + secondExample + "\n" +
		markdownLogStart + string(log) + markdownLogEnd)
	require.NoError(t, ValidatePublicationReport(reportpublication.FormatMarkdown, content))
	got, err := extractInventoryMarkdownLog(content)
	require.NoError(t, err)
	assert.Equal(t, log, got)

	report := filepath.Join(reportDirectory, "report-examples.md")
	root, err := os.OpenRoot(workspace)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, root.Close()) })
	require.NoError(t, root.MkdirAll(reportDirectory, 0o700))
	require.NoError(t, root.WriteFile(report, content, 0o600))
	inventory, err := InventoryReports(DiscoveryOptions{Workspace: workspace})
	require.NoError(t, err)
	require.Len(t, inventory.Reports, 1)
	assert.Equal(t, report, inventory.Reports[0].Path)
}

func TestMarkdownMembership_MultipleCompleteLogsRefuseBeforeMutation(t *testing.T) {
	for _, fence := range []string{"```", "`````"} {
		t.Run(fence, func(t *testing.T) {
			workspace := t.TempDir()
			requirePreviewSupport(t, workspace)
			first := addGroupEvaluation(t, workspace, "opa", "hidden", groupOldStart)
			last := addGroupEvaluation(t, workspace, "ampel", "visible", groupOldStart)
			orphan := addGroupEvaluation(t, workspace, "openscap", "orphan", groupOldStart)
			var sections []string
			for i, evaluation := range []string{first, last} {
				dir := t.TempDir()
				eval := fixtureEvaluator("policy", "target", filepath.Join(evaluation, "first.json"))
				path, err := eval.Write(dir, "json")
				require.NoError(t, err)
				log, err := os.ReadFile(path)
				require.NoError(t, err)
				sectionFence := fence
				if i == 1 {
					sectionFence = "````"
				}
				sections = append(sections, markdownLogPrefix+sectionFence+"yaml\n"+
					string(log)+"\n"+sectionFence+markdownLogSuffix)
			}
			report := filepath.Join(reportDirectory, "report-ambiguous.md")
			root, err := os.OpenRoot(workspace)
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, root.Close()) })
			require.NoError(t, root.MkdirAll(reportDirectory, 0o700))
			quoted := markdownLogPrefix + fence + "yaml\nexample: true\n" +
				fence + markdownLogSuffix
			content := strings.Join(sections, "\n"+quoted+"\n")
			require.NoError(t, root.WriteFile(report, []byte(content), 0o600))
			before := groupSnapshot(t, workspace)

			_, err = parseInventoryMarkdown([]byte(content))
			require.ErrorContains(t, err, "ambiguous")
			inventory, err := InventoryReports(DiscoveryOptions{Workspace: workspace})
			require.Error(t, err)
			assert.Nil(t, inventory)
			preview, err := Preview(previewOptions(t, workspace))
			require.Error(t, err)
			assert.Nil(t, preview)
			assert.Equal(t, CodeDiscovery, PreviewOutcome(preview, err).Error.Code)
			result, err := Run(executionOptions(t, workspace))
			require.Error(t, err)
			assert.Nil(t, result)
			outcome := ExecutionOutcome(result, err)
			assert.Equal(t, CodeDiscovery, outcome.Error.Code)
			assert.Empty(t, outcome.RemovedPaths)
			for _, evaluation := range []string{first, last, orphan} {
				assert.DirExists(t, filepath.Join(workspace, evaluation))
			}
			assert.Equal(t, before, groupSnapshot(t, workspace))
		})
	}
}

func TestExtractInventoryMarkdownLog_IncompleteLookalikesRemainAllowed(t *testing.T) {
	log := "unchanged: true\n"
	final := markdownLogStart + log + markdownLogEnd
	for _, lookalike := range []string{
		markdownLogPrefix + "not a fence\n",
		markdownLogStart + "unfinished findings\n",
		markdownLogPrefix + "`````yaml\nfindings\n````" + markdownLogSuffix,
		"`````" + markdownLogSuffix + markdownLogPrefix + "`````yaml\nunfinished\n",
	} {
		t.Run(lookalike, func(t *testing.T) {
			got, err := extractInventoryMarkdownLog([]byte(lookalike + "\n" + final))
			require.NoError(t, err)
			assert.Equal(t, log, string(got))
		})
	}
}

func TestExtractInventoryMarkdownLog_RefusesUncertainEarlierSections(t *testing.T) {
	for _, body := range []string{
		"evaluations: incomplete",
		"metadata:\n  type: EvaluationLog",
		"example: [unfinished",
	} {
		t.Run(body, func(t *testing.T) {
			first := markdownLogStart + body + markdownLogEnd
			final := markdownLogStart + "unchanged: true\n" + markdownLogEnd
			log, err := extractInventoryMarkdownLog([]byte(first + "\n" + final))
			require.ErrorContains(t, err, "ambiguous")
			assert.Nil(t, log)
		})
	}
}
