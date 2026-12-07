# MyGo 1.0 port: failing internal/app tests

Fifth full run on `mygo-1.0` (phase 3, after groups 5 and 8 merged): 1448 pass, 79 fail. Each test ran in its own process. Delete this file with docs/mygo-1.0-port.md once the port is done.

## Group 1 (58)

- TestAPIWorkflowPreservesIndependentContracts — panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
- TestAWidenedChoiceStaysChosen — ui_test.go:8130: Shift-click chose 1 rows, holds 1 and 2: true false
- TestAllowListFromSettingsAndToolbar — ui_test.go:1565: an empty allow list was not flagged
- TestBodyTabFormatIndentsTheDraftBody — ui_test.go:4631: ui: no element labeled "Request pane: Body" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is 
- TestBreakpointDialogValidatesEditsAndKeepsOriginalActionReachable — ui_test.go:756: Escape aborted a live request
- TestBreakpointTemplatesSaveAMessageAndApplyItAtALaterPauseOfThatPhase — ui_test.go:986: ui: no element labeled "Breakpoint template" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "C
- TestBulkEditAsksBeforeShowingCredentials — ui_test.go:5086: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it, it has no size, or it 
- TestCaptureCompactLayoutKeepsSearchUsableAcrossEmptyResults — ui_test.go:6875: empty results lost input focus or left the full inspector open
- TestCaptureDraftComparisonKeepsTheTrafficContextAndLastSend — ui_test.go:4207: menu item "Compare with source" is not shown
- TestCaptureFacetsIntersectAndResetOnlyTheActiveView — ui_test.go:7476: ui: no element labeled "Remove condition: app:Browser" takes a click at its middle: another or a scroll bar covers it, it has no size
- TestCapturePatternSearchSyntax — ui_test.go:7087: an invalid regular expression was not explained or stole editing focus
- TestCaptureSelectionFollowsKeysAndExcludesHiddenRows — ui_test.go:3770: ui: no element labeled "Clear unpinned requests…" takes a click at its middle: another or a scroll bar covers it, it has no size, or 
- TestCaptureSelectionSummarizesAndComparesArbitraryRequests — ui_test.go:5595: two-item P50 was not nearest rank
- TestCaptureStartsBelowThreeBars — ui_test.go:2661: the table's head is not 24 high: {222 105 48 32}
- TestCaptureTableScrollsAndKeepsEachViewsPlace — ui_test.go:1173: a new capture view must follow latest without inheriting another view's position
- TestCaptureUIUsesOnlyTheRunningListener — ui_test.go:1433: closed proxy must not advertise its old address
- TestCapturedRequestOpensInItsOwnTabsAndKeepsItsOriginal — ui_test.go:2414: ui: no element labeled "Request pane options" takes a click at its middle: another or a scroll bar covers it, it has no size, or it i
- TestCollectionDocumentationView — ui_test.go:7819: documentation view lacks its content: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right side
- TestConnectionDiagnosticsMatchTheTargetOriginAndKeepFilters — ui_test.go:7261: ui: no element labeled "Actual traffic" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is outs
- TestConnectionExplanationScrollsLongErrorsWithoutTruncatingDiagnostics — ui_test.go:1113: failure evidence is not visible
- TestConnectionExplanationsUseCapturedStageWithoutNeedingALog — ui_test.go:1081: wrong explanation for stage "DNS": ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "Ctrl K" "Show ri
- TestConnectionFailureCanBeFoundAndCopiedWithoutInventingAnHTTPError — ui_test.go:1026: missing stage-specific explanation or uncertainty
- TestCredentialsAreMaskedUntilRevealed — ui_test.go:2107: reveal did not show the captured header
- TestCurlImportAndCopyKeepExistingDrafts — ui_test.go:4582: ui: no element labeled "Bulk edit" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is outside t
- TestDeviceOnboardingCertificateHTTPSAndLiveTunnelRevocation — ui_test.go:5496: ui: no element labeled "Connect a device…" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is o
- TestEmptyTableRowAddsARow — ui_test.go:4740: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it, it has no size, or it 
- TestExperimentWorkbenchComparesIndependentRunsAndReopensWithoutSending — ui_test.go:7348: ui: no element labeled "Experiment #1" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "Ctrl K
- TestFilterTokensRemoveOnlyTheirOwnCondition — ui_test.go:7029: removing status cleared other conditions or left a stale token
- TestFirstResponseMovesOnlyAnUntouchedDivider — ui_test.go:5063: the first response left the request 45%
- TestHeaderCellsLineUpWithRows — ui_test.go:4673: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it, it has no size, or it 
- TestHeaderContextFilterUsesEitherSideContainsWithoutLeakingCredentials — ui_test.go:7516: ui: no element labeled "header key 1" opens its own menu at its middle: another covers it, it has no size, or it is outside the windo
- TestHeaderRowKeyboardRevealAndCustomMethod — ui_test.go:4960: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it, it has no size, or it 
- TestHeaderTableKeepsOrderDuplicatesAndDisabledRows — ui_test.go:4902: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it, it has no size, or it 
- TestHeaderValueColumnFitsACommonMediaType — ui_test.go:2846: the value cell is 16 wide, "application/json" needs 128 plus its padding
- TestJSONExpansionSurvivesIncomingTraffic — ui_test.go:2278: Space did not collapse the focused JSON node
- TestKeyboardDebuggingLoopDoesNotSendThroughDialogsOrRepeatWhileWaiting — ui_test.go:6666: list Enter did not inspect the focused request
- TestMethodMenuTypesACustomMethod — ui_test.go:5028: no method field in the menu: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar Stack
- TestNativeCommandsRespectModalScopeAndDraftCloseProtection — ui_test.go:6810: native command flow.edit unavailable
- TestOpenRequestsKeepDraftsAndConfirmClose — ui_test.go:4119: save-and-close failed to persist Draft A or move it into its collection
- TestQueryAutocompleteCompletesKeysAndValuesWithoutTakingEnterOrDown — ui_test.go:7194: key completion: query "sta"
- TestQuerySyntaxTurnsFinishedTokensIntoChips — ui_test.go:7136: finished token: status "", query "login status:4xx ", visible [2]
- TestReplayResultDoesNotStealFocusAndKeepsItsSource — ui_test.go:3813: inspect did not retain the exact replay response and source
- TestRequestBodyEditorKeepsTheDraftInSync — ui_test.go:1986: ui: no element labeled "Request body" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is outsid
- TestRequestBodyToolsLayout — ui_test.go:3422: body tools are not one row: type {234 151 94 120}, reader {391 191 100 28}, format {495 191 82 28}
- TestRequestResourcesPreserveDraftAndTreeExpansion — ui_test.go:1306: collapsing one collection affected the wrong branch
- TestRequestTabsFillTheRowAndHideMoreWhenTheyFit — ui_test.go:3504: the body's own actions have no More menu
- TestResponseHeaderShowsTheExchangeWithoutInventingAStatus — ui_test.go:2388: the response header removed connection diagnostics
- TestRuleEditorPersistsOrderingTogglesAndCapturedMock — ui_test.go:5288: ui: no element labeled "Response status" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is out
- TestSavedRequestHistoryShowsLinkedRunsReadOnly — ui_test.go:4009: ui: no element labeled "Run #1 result" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "Ctrl K
- TestSendCancellationKeepsTheSentSnapshotAndDoesNotRetry — ui_test.go:7613: a sourceless cancelled send was not retained in send history
- TestSendResultsSeparateFailuresAndLinkTheExactAttempt — ui_test.go:7771: old response was attributed to current edits
- TestSetupGuideAdvancesFromWhatTheAppObserves — ui_test.go:5999: guide true, current 1 true
- TestSetupGuideBannerClosesOnTheFirstDecryptedRequest — ui_test.go:6088: banner completion left guide true and picked 1
- TestSidebarRegionsScrollApart — ui_test.go:2699: the traffic region did not scroll: 275 → 275
- TestSourcesListsTheBusiestAndShowsTheRest — ui_test.go:2461: ui: no element labeled "Show all domains" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is ou
- TestSplitDoubleClickRestoresInspectorSplitters — ui_test.go:6427: table percent after double click = 56, want 44
- TestTheTrafficListTakesTheKeysOnLaunch — ui_test.go:8149: the arrow key did not move the inspector: {id:1 debugKey:7350c1e7-2b61-4142-966b-352077f997a6 debugRun: live:false replayOf:0 actions
- TestWebSocketBreakpointOverSessionAndPayloadValidation — ui_test.go:900: expired message pause remains actionable

## Group 2 (19)

- TestAPIContractRowMenu — menu_test.go:240: the API contract menu is missing "Open": []
- TestCollectionFolderMenuCreatesRequestsAndFolders — menu_test.go:196: the folder menu is missing "New request": []
- TestCollectionFolderMenuRunsThatFolder — menu_test.go:98: the folder menu is missing "Run…": []
- TestCollectionRequestMenuSendsCopiesAndGeneratesCode — menu_test.go:41: the request menu is missing "Send request": []
- TestCollectionRequestMenusMatch — menu_test.go:164: the request's right-click menu is empty
- TestDebugHistoryLinksExactSendsAndSurvivesRestartAndReusedIDs — debug_history_test.go:101: lost the applied scenario: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sideb
- TestFilterHistoryIgnoresASuggestionPick — input_history_test.go:294: suggestion pick left query "sta"
- TestFilterHistoryYieldsToOpenSuggestions — input_history_test.go:266: the filter suggestion list did not open: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Sh
- TestGRPCDocumentImportReflectionCallsAndPersistence — grpc_test.go:218: ui: no element labeled "Send message" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "Ctrl K
- TestGRPCEditorTabsCollapseIntoOneMenu — grpc_test.go:327: the select does not list Message: []
- TestPasteAsTextActionExpiresWhenTheDraftChanges — panic: runtime error: index out of range [-1] [recovered, repanicked]
- TestPasteAsTextRestoresTheOldDraftAndInsertsTheCommand — url_paste_test.go:84: the cURL command did not fill the draft: "POST" "https://old.test/start"
- TestPasteCurlIntoURLFillsTheWholeDraft — url_paste_test.go:51: method/URL = "GET" "https://api.example.com/projects"
- TestPasteCurlShowsParserWarningsOnTheNotice — url_paste_test.go:109: Chrome PowerShell command was not imported: "GET" "https://api.example.com/projects"
- TestSecondPasteInvalidatesTheFirstPasteAsTextAction — panic: runtime error: index out of range [-1] [recovered, repanicked]
- TestShortcutHelpYieldsToTextFocus — command_registry_test.go:303: Help › Keyboard Shortcuts kept its menu accelerator while the text field has focus: &{ID:app.shortcuts Label:Keyboard Sh
- TestSnapshotText — panic: test timed out after 1m50s
- TestTableRowMenuIsInTheInspectorMenu — menu_test.go:333: the row's menu is empty
- TestTableRowMenuOpensFromADurationCell — menu_test.go:302: right-clicking Duration opened [], want the row menu

## Group 3 (0)


## Group 4 (0)


## Group 5 (2)

- TestProtobufInspectorLoadsSchemaAndSelectsMessages — protobuf_test.go:453: missing "read FileDescriptorSet": [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sid
- TestVariableCompletionInHeaderAndAuthFields — variables_test.go:549: header value = "{{ba"

## Group 6 (0)


## Group 7 (0)


## Group 8 (0)
