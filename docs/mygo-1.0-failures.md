# MyGo 1.0 port: failing internal/app tests

Failures on MyGo v1.0.0-beta.6: 1500 pass, 27 fail (TestConcurrentRequestTabsOwnTheirResponses and TestAutoSelectHeapStaysFlatAtTheLimit can time out under the parallel run and pass alone). Each test ran in its own process. Delete this file with docs/mygo-1.0-port.md once the port is done.

## Group 1 (26)

- TestAPIWorkflowPreservesIndependentContracts — panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
- TestBreakpointDialogValidatesEditsAndKeepsOriginalActionReachable — ui_test.go:870: Escape aborted a live request
- TestBreakpointTemplatesSaveAMessageAndApplyItAtALaterPauseOfThatPhase — ui_test.go:1100: ui: no element labeled "Breakpoint template" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "
- TestCaptureCompactLayoutKeepsSearchUsableAcrossEmptyResults — ui_test.go:7026: empty results lost input focus or left the full inspector open
- TestCaptureDraftComparisonKeepsTheTrafficContextAndLastSend — ui_test.go:4331: menu item "Compare with source" is not shown
- TestCaptureSelectionSummarizesAndComparesArbitraryRequests — ui_test.go:5743: two-item P50 was not nearest rank
- TestCaptureStartsBelowThreeBars — ui_test.go:2782: the table's head is not 24 high: {222 105 48 32}
- TestCaptureTableScrollsAndKeepsEachViewsPlace — ui_test.go:1281: a new capture view must follow latest without inheriting another view's position
- TestCaptureUIUsesOnlyTheRunningListener — ui_test.go:1542: closed proxy must not advertise its old address
- TestCollectionDocumentationView — ui_test.go:7976: documentation view lacks its content: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right side
- TestExperimentWorkbenchComparesIndependentRunsAndReopensWithoutSending — ui_test.go:7518: filtered old run = "{\"value\":1,\"timestamp\":10}"
- TestHeaderContextFilterUsesEitherSideContainsWithoutLeakingCredentials — ui_test.go:7672: ui: no element labeled "header key 1" opens its own menu at its middle: another covers it, it has no size, or it is outside the windo
- TestHeaderValueColumnFitsACommonMediaType — ui_test.go:2969: the value cell is 16 wide, "application/json" needs 128 plus its padding
- TestJSONExpansionSurvivesIncomingTraffic — ui_test.go:2392: Space did not collapse the focused JSON node
- TestKeyboardDebuggingLoopDoesNotSendThroughDialogsOrRepeatWhileWaiting — ui_test.go:6817: list Enter did not inspect the focused request
- TestMethodMenuTypesACustomMethod — ui_test.go:5161: no method field in the menu: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar Stack
- TestNativeCommandsRespectModalScopeAndDraftCloseProtection — ui_test.go:6961: native command flow.edit unavailable
- TestOpenRequestsKeepDraftsAndConfirmClose — ui_test.go:4243: save-and-close failed to persist Draft A or move it into its collection
- TestQueryAutocompleteCompletesKeysAndValuesWithoutTakingEnterOrDown — ui_test.go:7339: Enter after free text: query "color:"
- TestReplayResultDoesNotStealFocusAndKeepsItsSource — ui_test.go:3937: inspect did not retain the exact replay response and source
- TestRequestResourcesPreserveDraftAndTreeExpansion — ui_test.go:1414: collapsing one collection affected the wrong branch
- TestSavedRequestHistoryShowsLinkedRunsReadOnly — ui_test.go:4133: ui: no element labeled "Run #1 result" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "Ctrl K
- TestSendResultsSeparateFailuresAndLinkTheExactAttempt — ui_test.go:7928: old response was attributed to current edits
- TestSidebarRegionsScrollApart — ui_test.go:2820: the traffic region did not scroll: 275 → 275
- TestTheTrafficListTakesTheKeysOnLaunch — ui_test.go:8308: the arrow key did not move the inspector: {id:1 debugKey:df522e2f-825c-44ac-b3f6-2e05e632c058 debugRun: live:false replayOf:0 actions
- TestWebSocketBreakpointOverSessionAndPayloadValidation — ui_test.go:1014: expired message pause remains actionable

## Group 2 (1)

- TestSnapshotText — panic: test timed out after 1m50s

## Group 3 (0)


## Group 4 (0)


## Group 5 (0)


## Group 6 (0)


## Group 7 (0)


## Group 8 (0)
