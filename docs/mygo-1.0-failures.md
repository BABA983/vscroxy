# MyGo 1.0 port: failing internal/app tests

Ninth full run on `mygo-1.0` (phase 3, after group 1 third pass): 1498 pass, 29 fail. Each test ran in its own process. Delete this file with docs/mygo-1.0-port.md once the port is done.

## Group 1 (28)

- TestAPIWorkflowPreservesIndependentContracts — panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
- TestBreakpointDialogValidatesEditsAndKeepsOriginalActionReachable — ui_test.go:867: Escape aborted a live request
- TestBreakpointTemplatesSaveAMessageAndApplyItAtALaterPauseOfThatPhase — ui_test.go:1097: ui: no element labeled "Breakpoint template" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "
- TestCaptureCompactLayoutKeepsSearchUsableAcrossEmptyResults — ui_test.go:7021: empty results lost input focus or left the full inspector open
- TestCaptureDraftComparisonKeepsTheTrafficContextAndLastSend — ui_test.go:4326: menu item "Compare with source" is not shown
- TestCapturePatternSearchSyntax — ui_test.go:7233: an invalid regular expression was not explained or stole editing focus
- TestCaptureSelectionSummarizesAndComparesArbitraryRequests — ui_test.go:5738: two-item P50 was not nearest rank
- TestCaptureStartsBelowThreeBars — ui_test.go:2779: the table's head is not 24 high: {222 105 48 32}
- TestCaptureTableScrollsAndKeepsEachViewsPlace — ui_test.go:1278: a new capture view must follow latest without inheriting another view's position
- TestCaptureUIUsesOnlyTheRunningListener — ui_test.go:1539: closed proxy must not advertise its old address
- TestCollectionDocumentationView — ui_test.go:7968: documentation view lacks its content: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right side
- TestExperimentWorkbenchComparesIndependentRunsAndReopensWithoutSending — ui_test.go:7510: filtered old run = "{\"value\":1,\"timestamp\":10}"
- TestFirstResponseMovesOnlyAnUntouchedDivider — ui_test.go:5191: the first response left the request 45%
- TestHeaderContextFilterUsesEitherSideContainsWithoutLeakingCredentials — ui_test.go:7664: ui: no element labeled "header key 1" opens its own menu at its middle: another covers it, it has no size, or it is outside the windo
- TestHeaderValueColumnFitsACommonMediaType — ui_test.go:2964: the value cell is 16 wide, "application/json" needs 128 plus its padding
- TestJSONExpansionSurvivesIncomingTraffic — ui_test.go:2389: Space did not collapse the focused JSON node
- TestKeyboardDebuggingLoopDoesNotSendThroughDialogsOrRepeatWhileWaiting — ui_test.go:6812: list Enter did not inspect the focused request
- TestMethodMenuTypesACustomMethod — ui_test.go:5156: no method field in the menu: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar Stack
- TestNativeCommandsRespectModalScopeAndDraftCloseProtection — ui_test.go:6956: native command flow.edit unavailable
- TestOpenRequestsKeepDraftsAndConfirmClose — ui_test.go:4238: save-and-close failed to persist Draft A or move it into its collection
- TestQueryAutocompleteCompletesKeysAndValuesWithoutTakingEnterOrDown — ui_test.go:7342: key completion: query "status:"
- TestReplayResultDoesNotStealFocusAndKeepsItsSource — ui_test.go:3932: inspect did not retain the exact replay response and source
- TestRequestResourcesPreserveDraftAndTreeExpansion — ui_test.go:1411: collapsing one collection affected the wrong branch
- TestSavedRequestHistoryShowsLinkedRunsReadOnly — ui_test.go:4128: ui: no element labeled "Run #1 result" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "Ctrl K
- TestSendResultsSeparateFailuresAndLinkTheExactAttempt — ui_test.go:7920: old response was attributed to current edits
- TestSidebarRegionsScrollApart — ui_test.go:2817: the traffic region did not scroll: 275 → 275
- TestTheTrafficListTakesTheKeysOnLaunch — ui_test.go:8300: the arrow key did not move the inspector: {id:1 debugKey:d5ba78b5-4143-4d1a-9fae-10ba975f7292 debugRun: live:false replayOf:0 actions
- TestWebSocketBreakpointOverSessionAndPayloadValidation — ui_test.go:1011: expired message pause remains actionable

## Group 2 (1)

- TestSnapshotText — panic: test timed out after 1m50s

## Group 3 (0)


## Group 4 (0)


## Group 5 (0)


## Group 6 (0)


## Group 7 (0)


## Group 8 (0)
