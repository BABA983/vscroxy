# MyGo 1.0 port: failing internal/app tests

Seventh full run on `mygo-1.0` (phase 3, after group 1 merged): 1485 pass, 42 fail. Each test ran in its own process. Delete this file with docs/mygo-1.0-port.md once the port is done.

## Group 1 (40)

- TestAPIWorkflowPreservesIndependentContracts — panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
- TestBreakpointDialogValidatesEditsAndKeepsOriginalActionReachable — ui_test.go:763: Escape aborted a live request
- TestBreakpointTemplatesSaveAMessageAndApplyItAtALaterPauseOfThatPhase — ui_test.go:993: ui: no element labeled "Breakpoint template" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "C
- TestCaptureCompactLayoutKeepsSearchUsableAcrossEmptyResults — ui_test.go:6904: empty results lost input focus or left the full inspector open
- TestCaptureDraftComparisonKeepsTheTrafficContextAndLastSend — ui_test.go:4227: menu item "Compare with source" is not shown
- TestCaptureFacetsIntersectAndResetOnlyTheActiveView — ui_test.go:7505: ui: no element labeled "Remove condition: app:Browser" takes a click at its middle: another or a scroll bar covers it, it has no size
- TestCapturePatternSearchSyntax — ui_test.go:7116: an invalid regular expression was not explained or stole editing focus
- TestCaptureSelectionFollowsKeysAndExcludesHiddenRows — ui_test.go:3790: ui: no element labeled "Clear unpinned requests…" takes a click at its middle: another or a scroll bar covers it, it has no size, or 
- TestCaptureSelectionSummarizesAndComparesArbitraryRequests — ui_test.go:5624: two-item P50 was not nearest rank
- TestCaptureStartsBelowThreeBars — ui_test.go:2681: the table's head is not 24 high: {222 105 48 32}
- TestCaptureTableScrollsAndKeepsEachViewsPlace — ui_test.go:1180: a new capture view must follow latest without inheriting another view's position
- TestCaptureUIUsesOnlyTheRunningListener — ui_test.go:1441: closed proxy must not advertise its old address
- TestCollectionDocumentationView — ui_test.go:7849: documentation view lacks its content: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right side
- TestConnectionDiagnosticsMatchTheTargetOriginAndKeepFilters — ui_test.go:7290: ui: no element labeled "Actual traffic" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is outs
- TestConnectionExplanationsUseCapturedStageWithoutNeedingALog — ui_test.go:1094: ui: no element labeled "Copy diagnostics" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is ou
- TestConnectionFailureCanBeFoundAndCopiedWithoutInventingAnHTTPError — ui_test.go:1036: ui: no element labeled "Copy diagnostics" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is ou
- TestCurlImportAndCopyKeepExistingDrafts — ui_test.go:4603: ui: no element labeled "Bulk edit" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is outside t
- TestDeviceOnboardingCertificateHTTPSAndLiveTunnelRevocation — ui_test.go:5525: ui: no element labeled "Connect a device…" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is o
- TestExperimentWorkbenchComparesIndependentRunsAndReopensWithoutSending — ui_test.go:7393: filtered old run = "{\"value\":1,\"timestamp\":10}"
- TestFilterTokensRemoveOnlyTheirOwnCondition — ui_test.go:7058: removing status cleared other conditions or left a stale token
- TestFirstResponseMovesOnlyAnUntouchedDivider — ui_test.go:5091: the first response left the request 45%
- TestHeaderContextFilterUsesEitherSideContainsWithoutLeakingCredentials — ui_test.go:7545: ui: no element labeled "header key 1" opens its own menu at its middle: another covers it, it has no size, or it is outside the windo
- TestHeaderValueColumnFitsACommonMediaType — ui_test.go:2866: the value cell is 16 wide, "application/json" needs 128 plus its padding
- TestJSONExpansionSurvivesIncomingTraffic — ui_test.go:2291: Space did not collapse the focused JSON node
- TestKeyboardDebuggingLoopDoesNotSendThroughDialogsOrRepeatWhileWaiting — ui_test.go:6695: list Enter did not inspect the focused request
- TestMethodMenuTypesACustomMethod — ui_test.go:5056: no method field in the menu: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar Stack
- TestNativeCommandsRespectModalScopeAndDraftCloseProtection — ui_test.go:6839: native command flow.edit unavailable
- TestOpenRequestsKeepDraftsAndConfirmClose — ui_test.go:4139: save-and-close failed to persist Draft A or move it into its collection
- TestQueryAutocompleteCompletesKeysAndValuesWithoutTakingEnterOrDown — ui_test.go:7223: key completion: query "status:"
- TestQuerySyntaxTurnsFinishedTokensIntoChips — ui_test.go:7185: ui: no element labeled "Edit condition: status:4xx" takes a click at its middle: another or a scroll bar covers it, it has no size, o
- TestReplayResultDoesNotStealFocusAndKeepsItsSource — ui_test.go:3833: inspect did not retain the exact replay response and source
- TestRequestBodyEditorKeepsTheDraftInSync — ui_test.go:2021: the editor did not write the draft: ""
- TestRequestResourcesPreserveDraftAndTreeExpansion — ui_test.go:1313: collapsing one collection affected the wrong branch
- TestRuleEditorPersistsOrderingTogglesAndCapturedMock — ui_test.go:5317: ui: no element labeled "Response status" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is out
- TestSavedRequestHistoryShowsLinkedRunsReadOnly — ui_test.go:4029: ui: no element labeled "Run #1 result" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "Ctrl K
- TestSendResultsSeparateFailuresAndLinkTheExactAttempt — ui_test.go:7801: old response was attributed to current edits
- TestSidebarRegionsScrollApart — ui_test.go:2719: the traffic region did not scroll: 275 → 275
- TestSplitDoubleClickRestoresInspectorSplitters — ui_test.go:6456: table percent after double click = 56, want 44
- TestTheTrafficListTakesTheKeysOnLaunch — ui_test.go:8181: the arrow key did not move the inspector: {id:1 debugKey:44cd7123-3ce2-4cee-a42b-5b4dd14a9e7f debugRun: live:false replayOf:0 actions
- TestWebSocketBreakpointOverSessionAndPayloadValidation — ui_test.go:907: expired message pause remains actionable

## Group 2 (1)

- TestSnapshotText — panic: test timed out after 1m50s

## Group 3 (0)


## Group 4 (0)


## Group 5 (1)

- TestVariableCompletionInHeaderAndAuthFields — variables_test.go:549: header value = "{{ba"

## Group 6 (0)


## Group 7 (0)


## Group 8 (0)
