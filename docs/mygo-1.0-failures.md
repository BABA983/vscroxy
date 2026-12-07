# MyGo 1.0 port: failing internal/app tests

Third full run on `mygo-1.0` (phase 3, after groups 6, 7 and 8 round 2 merged): 1391 pass, 136 fail. Each test ran in its own process. Delete this file with docs/mygo-1.0-port.md once the port is done.

## Group 1 (66)

- TestAPIWorkflowPreservesIndependentContracts — panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
- TestAWidenedChoiceStaysChosen — ui_test.go:8130: Shift-click chose 1 rows, holds 1 and 2: true false
- TestActiveToolChipsChangeConfigurationInBothWorkspaces — ui_test.go:282: ui: no element labeled "Close tab: Settings" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "C
- TestAllowListFromSettingsAndToolbar — ui_test.go:1565: an empty allow list was not flagged
- TestBatchReplaySendsChosenRequestsInOrder — ui_test.go:5723: the batch replay did not finish
- TestBodyAutomaticallyChoosesAUsableMode — ui_test.go:2135: switching requests kept an unusable body mode
- TestBodyModeSurvivesIncomingTraffic — ui_test.go:2235: manual body mode was not selected
- TestBodyTabFormatIndentsTheDraftBody — ui_test.go:4631: ui: no element labeled "Request pane: Body" takes a click at its middle: another or a scroll bar covers it, it has no size, or it is 
- TestBodyTextFindKeepsContextAndCannotEditCapture — ui_test.go:2161: search did not count matches: ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "Ctrl K" "Show right s
- TestBreakpointDialogValidatesEditsAndKeepsOriginalActionReachable — ui_test.go:756: Escape aborted a live request
- TestBreakpointTemplatesSaveAMessageAndApplyItAtALaterPauseOfThatPhase — ui_test.go:986: ui: no element labeled "Breakpoint template" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "C
- TestBulkEditAsksBeforeShowingCredentials — ui_test.go:5086: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it, it has no size, or it 
- TestCaptureCompactLayoutKeepsSearchUsableAcrossEmptyResults — ui_test.go:6875: empty results lost input focus or left the full inspector open
- TestCaptureDetailSurvivesUnrelatedTraffic — ui_test.go:3675: diff did not move to the later change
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
- TestDiffDistinguishesAnEmptyBaselineFromNoBaseline — ui_test.go:3832: an empty HTTP response was incorrectly treated as no baseline
- TestEmptyTableRowAddsARow — ui_test.go:4740: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it, it has no size, or it 
- TestExperimentWorkbenchComparesIndependentRunsAndReopensWithoutSending — panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
- TestFilterTokensRemoveOnlyTheirOwnCondition — ui_test.go:7029: removing status cleared other conditions or left a stale token
- TestFirstResponseMovesOnlyAnUntouchedDivider — ui_test.go:5063: the first response left the request 45%
- TestGraphQLRuleEditorPersistsAndPreviewsSelection — ui_test.go:5156: selected operation preview did not match [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right s
- TestHeaderCellsLineUpWithRows — ui_test.go:4673: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it, it has no size, or it 
- TestHeaderContextFilterUsesEitherSideContainsWithoutLeakingCredentials — ui_test.go:7516: ui: no element labeled "header key 1" opens its own menu at its middle: another covers it, it has no size, or it is outside the windo
- TestHeaderRowKeyboardRevealAndCustomMethod — ui_test.go:4960: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it, it has no size, or it 
- TestHeaderTableKeepsOrderDuplicatesAndDisabledRows — ui_test.go:4902: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it, it has no size, or it 
- TestHeaderValueColumnFitsACommonMediaType — ui_test.go:2846: the value cell is 16 wide, "application/json" needs 128 plus its padding
- TestJSONExpansionSurvivesIncomingTraffic — ui_test.go:2278: Space did not collapse the focused JSON node
- TestKeyboardDebuggingLoopDoesNotSendThroughDialogsOrRepeatWhileWaiting — ui_test.go:6660: search submission did not move focus to the request list
- TestMethodMenuTypesACustomMethod — ui_test.go:5028: no method field in the menu: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar Stack
- TestNativeCommandsRespectModalScopeAndDraftCloseProtection — ui_test.go:6810: native command flow.edit unavailable
- TestOpenRequestsKeepDraftsAndConfirmClose — ui_test.go:4119: save-and-close failed to persist Draft A or move it into its collection
- TestQueryAutocompleteCompletesKeysAndValuesWithoutTakingEnterOrDown — ui_test.go:7183: Enter after free text: query "lo"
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
- TestTheTrafficListTakesTheKeysOnLaunch — ui_test.go:8149: the arrow key did not move the inspector: {id:1 debugKey:bee8ba39-a6dc-4761-bd59-cd5db7a8cb34 debugRun: live:false replayOf:0 actions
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
- TestSnapshotText — snapshots_test.go:184: missing "In · bytes-back": [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar S
- TestTableRowMenuIsInTheInspectorMenu — menu_test.go:333: the row's menu is empty
- TestTableRowMenuOpensFromADurationCell — menu_test.go:302: right-clicking Duration opened [], want the row menu

## Group 3 (21)

- TestAdvancedReplayCountsCompletedAndCanceledSends — replay_test.go:201: replay did not finish
- TestAdvancedReplayIntervalSpacesStarts — replay_test.go:322: replay did not finish
- TestAdvancedReplayRunsConcurrentlyAndSummarizesStatuses — replay_test.go:150: replay did not finish
- TestAutoSelectHeapStaysFlatAtTheLimit — steady_state_test.go:68: 500 arrivals: 35.2 MiB, 500 rows, 0 open documents
- TestBodyFindBadRegexShowsTheErrorAndNoMatches — body_find_test.go:252: invalid regex error is not inline: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right s
- TestBodyFindCaseSensitiveNeedsFindFocus — body_find_test.go:144: find command find.match-case is unavailable while the bar is focused
- TestBodyFindOptionKeysPressOnce — body_find_test.go:118: press 1 did not flip match-case exactly once: got false, want true
- TestBodyFindSurvivesReformattedAnswer — body_find_test.go:185: typed query = "{\"\"a\": 1", want "\"a\": 1"
- TestCaptureSplitRowClickSelectsAndFocusesItsGroup — capture_split_test.go:407: row "3 500 POST" is not drawn
- TestCaptureSplitShowsDataRowsInBothGroups — capture_split_test.go:310: group 1 owns no visible, marked data row: {Role:0 Name: Value: Description: Placeholder: RoleDescription: Bounds:{X:0 Y:0 W
- TestCodeMockEditorAndSavedRuleLifecycle — scripts_test.go:522: mock script editor = [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar Stacked l
- TestCollectionRecordingUIReflectsRemoteScopeAndGuardsRunningForm — collection_recording_ui_test.go:72: disabled form shows stale local scope: {open:true reviewed:false collection:Local draft environment:Other hosts:dr
- TestCollectionRecordingUIStartStopAndDismiss — collection_recording_ui_test.go:45: running counters not visible
- TestContextMenuOpensAtThePointerAndMarksItsRow — menu_position_test.go:34: the tree menu did not open: []
- TestGlobalSearchCommandsAreRegistered — global_search_test.go:303: typing after search.focus left the query "findmex", want the selected text replaced
- TestGlobalSearchOptionsChangeMatches — global_search_test.go:131: match case = 5, want 4
- TestHeaderGridCompletesNamesAndValues — httpdocs_test.go:70: header name completion did not open: {field: kind:0 header: open:false selected:0 start:0 caret:0 dismissed: pending:<nil>}
- TestHeaderGridKeepsVariableCompletion — httpdocs_test.go:112: variable completion did not win over the header value: {field: kind:0 header: open:false selected:0 start:0 caret:0 dismissed: p
- TestReplayDialogSingleSendRestoresInspectNotification — replay_test.go:275: replay did not finish
- TestSplitRightAndCloseGroupCommands — capture_split_test.go:259: Split Right stayed enabled with two groups
- TestUIScreensUseTheCatalog — i18n_test.go:136: not a catalog message: protobuf_ui.go: "Message %d"

## Group 4 (0)


## Group 5 (27)

- TestACapturedRequestIsEditedInPlaceAndDiscardedBackToTheCapture — scenarios_ui_test.go:120: discarding edits did not reopen the capture as it was
- TestAutoGeneratedHeadersRespectUserHeadersAndCount — auto_headers_test.go:89: the chip does not count the remaining generated rows: [Main window Hide sidebar Commands Search requests, traffic and command
- TestBodyMenuCopiesJSONAtCaret — json_breadcrumbs_test.go:314: ui: no element labeled "Copy JSONPath" among ["JSON path" "$" "Sibling keys and indices: $" "▾" "›" "data" "Sibling keys
- TestBreadcrumbBarSegmentsAndClipboard — json_breadcrumbs_test.go:53: bar = "$"
- TestBreadcrumbSegmentsMoveTheCaret — panic: runtime error: index out of range [1] with length 1 [recovered, repanicked]
- TestBreadcrumbSiblingMenuJumps — panic: runtime error: index out of range [-1] [recovered, repanicked]
- TestBreakpointModalKeysResolveThePause — https_test.go:183: the pause was not resolved
- TestComposeTemplateFillsAnEmptyDraftAndIsGoneOnceDirty — rules_compose_raw_test.go:137: Start from stayed on a dirty draft: ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "C
- TestNetworkModalEditsAndConfirmsDeletionAt960 — network_test.go:343: ui: no element labeled "Custom preset" among ["Custom network presets" "Custom network presets" "HTTP, inspected HTTPS, SSE and W
- TestNetworkRuleEditorCopiesConditionsAndPersists — network_test.go:439: preset values were not copied: &{Name:Rule DownPerSec:0 UpPerSec:0 Latency:0s FailurePercent:0}
- TestProtobufInspectorLoadsSchemaAndSelectsMessages — protobuf_test.go:365: missing "2 of 2 messages": [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar Si
- TestQuickFixShortcutOnAndOffAVariable — quickfix_test.go:301: Cmd+. did not open fixes on the variable
- TestRawJoinsThePaneRowsOnlyWithRoom — rules_compose_raw_test.go:214: the wide response row has no More menu: ui: no element labeled "Response pane options" takes a click at its middle: ano
- TestRequestConsoleAndRunsAreVisibleWithoutReexecution — panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
- TestResponseCheckHintDismissalLastsForTheSession — polish_response_ui_test.go:259: the hint stayed after it was dismissed
- TestRulesFilterHidesNonMatchingRows — rules_compose_raw_test.go:34: rules did not list before filtering: ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and commands" "C
- TestRulesMultiSelectDisablesEveryChosenRule — rules_compose_raw_test.go:79: ui: no element labeled "Rule 1: Alpha" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and comm
- TestSaveResponseMenuDisablesExampleForUnsavedDraft — polish_response_ui_test.go:70: saved request: Save as example = {Role:40 Name:Save as example Value: Description:Save as example · Save the request fi
- TestSavedCaptureFilterWriteFailureIsVisible — capture_views_test.go:531: a failed write was not reported: "Could not save filters: open /tmp/TestSavedCaptureFilterWriteFailureIsVisible1382128959/0
- TestSavedCaptureFiltersSurviveRestart — capture_views_test.go:447: saving did not report what it did: [Views New view Capture view: Failing calls Failing calls Quick filter: Failing calls Fa
- TestSavedSendOffersAddCheckHint — polish_response_ui_test.go:228: Add check left the focus outside the new check's Expected status: [Main window Hide sidebar Commands Search requests, 
- TestScenarioRulesUIControlsSavedAndRunningConfiguration — scenarios_ui_test.go:312: the test did not number the global rule alone: ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and comman
- TestSendFailureOffersCertificateAllowThenSendAgain — send_failure_ui_test.go:39: Send again missing after allowing: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show ri
- TestVariableCompletionInHeaderAndAuthFields — variables_test.go:543: no header completion: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar Stacke
- TestViewsAreNamedByWhatTheyShowAndCanBeRenamed — capture_views_test.go:835: ui: no element labeled "Filter name" among ["Views" "New view" "Capture view: api.example.com · 4xx" "api.example.com · 4xx
- TestWebSocketMessageProtobufViews — ws_session_test.go:68: ui: no element labeled "Session message 1" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and command
- TestWebSocketSessionKeepsConnectionAndRecordsPeerClose — ws_session_test.go:302: ui: no element labeled "Session message 210" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and comm

## Group 6 (0)


## Group 7 (0)


## Group 8 (3)

- TestBodyViewReadsTheDraftAsAFormOrProtobuf — inspector_tools_test.go:369: reading the draft as Protobuf changed it or showed nothing: ["Main window" "Hide sidebar" "Commands" "Search requests, tr
- TestInspectorStructuredErrorsRemainVisibleAndResetOnNewFlow — inspector_tools_test.go:482: new flow retained the old decoder/error:  [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K
- TestSocketIODocumentEmitACKScopeAndPersistence — socketio_test.go:98: Socket.IO did not settle: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar Stac
