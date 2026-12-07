# MyGo 1.0 port: failing internal/app tests

Second full run on `mygo-1.0` (phase 3, after groups 1, 4 and 8 merged): 1352 pass, 175 fail. Each test ran in its own process. Delete this file with docs/mygo-1.0-port.md once the port is done.

## Group 1 (70)

- TestAPIWorkflowPreservesIndependentContracts — panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
- TestAWidenedChoiceStaysChosen — ui_test.go:8135: Shift-click chose 1 rows, holds 1 and 2: true false
- TestActiveToolChipsChangeConfigurationInBothWorkspaces — ui_test.go:282: ui: no element labeled "Close tab: Settings" among ["Main window" "Hide sidebar" "Commands" "Search requests, 
- TestAllowListFromSettingsAndToolbar — ui_test.go:1565: an empty allow list was not flagged
- TestBatchReplaySendsChosenRequestsInOrder — ui_test.go:5729: the batch replay did not finish
- TestBodyAutomaticallyChoosesAUsableMode — ui_test.go:2135: switching requests kept an unusable body mode
- TestBodyModeSurvivesIncomingTraffic — ui_test.go:2241: manual body mode was not selected
- TestBodyTabFormatIndentsTheDraftBody — ui_test.go:4637: ui: no element labeled "Request pane: Body" takes a click at its middle: another or a scroll bar covers it, it
- TestBodyTextFindKeepsContextAndCannotEditCapture — ui_test.go:2156: Find in the body reader searched traffic instead
- TestBreakpointDialogValidatesEditsAndKeepsOriginalActionReachable — ui_test.go:756: Escape aborted a live request
- TestBreakpointTemplatesSaveAMessageAndApplyItAtALaterPauseOfThatPhase — ui_test.go:986: ui: no element labeled "Breakpoint template" among ["Main window" "Hide sidebar" "Commands" "Search requests, 
- TestBulkEditAsksBeforeShowingCredentials — ui_test.go:5092: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it,
- TestCaptureCompactLayoutKeepsSearchUsableAcrossEmptyResults — ui_test.go:6880: empty results lost input focus or left the full inspector open
- TestCaptureDetailSurvivesUnrelatedTraffic — ui_test.go:3681: diff did not move to the later change
- TestCaptureDraftComparisonKeepsTheTrafficContextAndLastSend — ui_test.go:4213: menu item "Compare with source" is not shown
- TestCaptureFacetsIntersectAndResetOnlyTheActiveView — ui_test.go:7481: ui: no element labeled "Remove condition: app:Browser" takes a click at its middle: another or a scroll bar co
- TestCapturePatternSearchSyntax — ui_test.go:7092: an invalid regular expression was not explained or stole editing focus
- TestCaptureSelectionFollowsKeysAndExcludesHiddenRows — ui_test.go:3776: ui: no element labeled "Clear unpinned requests…" takes a click at its middle: another or a scroll bar covers 
- TestCaptureSelectionSummarizesAndComparesArbitraryRequests — ui_test.go:5601: two-item P50 was not nearest rank
- TestCaptureStartsBelowThreeBars — ui_test.go:2667: the table's head is not 24 high: {222 105 48 32}
- TestCaptureTableScrollsAndKeepsEachViewsPlace — ui_test.go:1173: a new capture view must follow latest without inheriting another view's position
- TestCaptureUIUsesOnlyTheRunningListener — ui_test.go:1433: closed proxy must not advertise its old address
- TestCapturedRequestOpensInItsOwnTabsAndKeepsItsOriginal — ui_test.go:2420: ui: no element labeled "Request pane options" takes a click at its middle: another or a scroll bar covers it, 
- TestCollectionDocumentationView — ui_test.go:7824: documentation view lacks its content: [Main window Hide sidebar Commands Search requests, traffic and commands
- TestConnectionDiagnosticsMatchTheTargetOriginAndKeepFilters — ui_test.go:7266: ui: no element labeled "Actual traffic" takes a click at its middle: another or a scroll bar covers it, it has
- TestConnectionExplanationScrollsLongErrorsWithoutTruncatingDiagnostics — ui_test.go:1113: failure evidence is not visible
- TestConnectionExplanationsUseCapturedStageWithoutNeedingALog — ui_test.go:1081: wrong explanation for stage "DNS": ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and comm
- TestConnectionFailureCanBeFoundAndCopiedWithoutInventingAnHTTPError — ui_test.go:1026: missing stage-specific explanation or uncertainty
- TestCredentialsAreMaskedUntilRevealed — ui_test.go:2107: reveal did not show the captured header
- TestCurlImportAndCopyKeepExistingDrafts — ui_test.go:4588: ui: no element labeled "Bulk edit" takes a click at its middle: another or a scroll bar covers it, it has no s
- TestDesktopLayoutDefaultsSideBySideAndSwitchesWithoutLosingCaptureContext — ui_test.go:6324: inspector not reachable in expected layout: table {222 105 1218 407.12}, title {234 638.56 112 16}, right fals
- TestDeviceOnboardingCertificateHTTPSAndLiveTunnelRevocation — ui_test.go:5502: ui: no element labeled "Connect a device…" takes a click at its middle: another or a scroll bar covers it, it 
- TestDiffDistinguishesAnEmptyBaselineFromNoBaseline — ui_test.go:3838: an empty HTTP response was incorrectly treated as no baseline
- TestEditorRequestTabsStayWholeWords — ui_test.go:3466: the Auth tab is cut to 39 of 41
- TestEmptyTableRowAddsARow — ui_test.go:4746: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it,
- TestExperimentWorkbenchComparesIndependentRunsAndReopensWithoutSending — panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
- TestFilterTokensRemoveOnlyTheirOwnCondition — ui_test.go:7034: removing status cleared other conditions or left a stale token
- TestFirstResponseMovesOnlyAnUntouchedDivider — ui_test.go:5069: the first response left the request 45%
- TestGraphQLRuleEditorPersistsAndPreviewsSelection — ui_test.go:5162: selected operation preview did not match [Main window Hide sidebar Commands Search requests, traffic and comma
- TestHeaderCellsLineUpWithRows — ui_test.go:4679: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it,
- TestHeaderContextFilterUsesEitherSideContainsWithoutLeakingCredentials — ui_test.go:7521: ui: no element labeled "header key 1" opens its own menu at its middle: another covers it, it has no size, or 
- TestHeaderRowKeyboardRevealAndCustomMethod — ui_test.go:4966: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it,
- TestHeaderTableKeepsOrderDuplicatesAndDisabledRows — ui_test.go:4908: ui: no element labeled "Request pane: Headers" takes a click at its middle: another or a scroll bar covers it,
- TestHeaderValueColumnFitsACommonMediaType — ui_test.go:2852: the value cell is 16 wide, "application/json" needs 128 plus its padding
- TestJSONExpansionSurvivesIncomingTraffic — ui_test.go:2278: ui: no element labeled "Expand response JSON /data/nested" takes a click at its middle: another or a scroll ba
- TestKeyboardDebuggingLoopDoesNotSendThroughDialogsOrRepeatWhileWaiting — ui_test.go:6665: search submission did not move focus to the request list
- TestMethodMenuTypesACustomMethod — ui_test.go:5034: no method field in the menu: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K S
- TestNarrowResponsePaneKeepsItsTabsAndNumbers — ui_test.go:2727: Timing tab is not wholly visible: ui: no element labeled "Response pane: Timing" among ["Main window" "Hide si
- TestNativeCommandsRespectModalScopeAndDraftCloseProtection — ui_test.go:6815: native command flow.edit unavailable
- TestOpenRequestsKeepDraftsAndConfirmClose — ui_test.go:4125: save-and-close failed to persist Draft A or move it into its collection
- TestQueryAutocompleteCompletesKeysAndValuesWithoutTakingEnterOrDown — ui_test.go:7188: Enter after free text: query "lo"
- TestQuerySyntaxTurnsFinishedTokensIntoChips — ui_test.go:7141: finished token: status "", query "login status:4xx ", visible [2]
- TestReplayResultDoesNotStealFocusAndKeepsItsSource — ui_test.go:3819: inspect did not retain the exact replay response and source
- TestRequestBodyEditorKeepsTheDraftInSync — ui_test.go:1986: ui: no element labeled "Request body" takes a click at its middle: another or a scroll bar covers it, it has n
- TestRequestBodyToolsLayout — ui_test.go:3428: body tools are not one row: type {234 151 94 120}, reader {391 191 100 28}, format {495 191 82 28}
- TestRequestResourcesPreserveDraftAndTreeExpansion — ui_test.go:1306: collapsing one collection affected the wrong branch
- TestRequestRunsOpenInTheRightSidebar — ui_test.go:3355: ui: no element labeled "Open request runs" among ["Main window" "Hide sidebar" "Commands" "Search requests, tr
- TestRequestTabsFillTheRowAndHideMoreWhenTheyFit — ui_test.go:3510: the body's own actions have no More menu
- TestResponseHeaderShowsTheExchangeWithoutInventingAStatus — ui_test.go:2394: the response header removed connection diagnostics
- TestRuleEditorPersistsOrderingTogglesAndCapturedMock — ui_test.go:5294: ui: no element labeled "Response status" takes a click at its middle: another or a scroll bar covers it, it ha
- TestSavedRequestHistoryShowsLinkedRunsReadOnly — ui_test.go:4015: ui: no element labeled "Run #1 result" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffi
- TestSendCancellationKeepsTheSentSnapshotAndDoesNotRetry — ui_test.go:7618: a sourceless cancelled send was not retained in send history
- TestSendResultsSeparateFailuresAndLinkTheExactAttempt — ui_test.go:7776: old response was attributed to current edits
- TestSetupGuideAdvancesFromWhatTheAppObserves — ui_test.go:6005: guide true, current 1 true
- TestSetupGuideBannerClosesOnTheFirstDecryptedRequest — ui_test.go:6094: banner completion left guide true and picked 1
- TestSidebarRegionsScrollApart — ui_test.go:2705: the traffic region did not scroll: 275 → 275
- TestSourcesListsTheBusiestAndShowsTheRest — ui_test.go:2467: ui: no element labeled "Show all domains" takes a click at its middle: another or a scroll bar covers it, it h
- TestSplitDoubleClickRestoresInspectorSplitters — ui_test.go:6433: table percent after double click = 56, want 44
- TestTheTrafficListTakesTheKeysOnLaunch — ui_test.go:8154: the arrow key did not move the inspector: {id:1 debugKey:ccc71635-e975-4c15-a14b-132d29fb2a90 debugRun: live:f
- TestWebSocketBreakpointOverSessionAndPayloadValidation — ui_test.go:900: expired message pause remains actionable

## Group 2 (20)

- TestAPIContractRowMenu — menu_test.go:240: the API contract menu is missing "Open": []
- TestCollectionFolderMenuCreatesRequestsAndFolders — menu_test.go:196: the folder menu is missing "New request": []
- TestCollectionFolderMenuRunsThatFolder — menu_test.go:98: the folder menu is missing "Run…": []
- TestCollectionRequestMenuSendsCopiesAndGeneratesCode — menu_test.go:41: the request menu is missing "Send request": []
- TestCollectionRequestMenusMatch — menu_test.go:164: the request's right-click menu is empty
- TestCollectionTreeRowKeysActOnTheFocusedRow — command_registry_test.go:373: the request row lost the keyboard before F2
- TestDebugHistoryLinksExactSendsAndSurvivesRestartAndReusedIDs — debug_history_test.go:101: lost the applied scenario: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Sho
- TestFilterHistoryIgnoresASuggestionPick — input_history_test.go:294: suggestion pick left query "sta"
- TestFilterHistoryYieldsToOpenSuggestions — input_history_test.go:266: the filter suggestion list did not open: [Main window Hide sidebar Commands Search requests, traffic and comma
- TestGRPCDocumentImportReflectionCallsAndPersistence — grpc_test.go:218: ui: no element labeled "Send message" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffic
- TestGRPCEditorTabsCollapseIntoOneMenu — grpc_test.go:327: the select does not list Message: []
- TestPasteAsTextActionExpiresWhenTheDraftChanges — panic: runtime error: index out of range [-1] [recovered, repanicked]
- TestPasteAsTextRestoresTheOldDraftAndInsertsTheCommand — url_paste_test.go:84: the cURL command did not fill the draft: "POST" "https://old.test/start"
- TestPasteCurlIntoURLFillsTheWholeDraft — url_paste_test.go:51: method/URL = "GET" "https://api.example.com/projects"
- TestPasteCurlShowsParserWarningsOnTheNotice — url_paste_test.go:109: Chrome PowerShell command was not imported: "GET" "https://api.example.com/projects"
- TestSecondPasteInvalidatesTheFirstPasteAsTextAction — panic: runtime error: index out of range [-1] [recovered, repanicked]
- TestShortcutHelpYieldsToTextFocus — command_registry_test.go:303: Help › Keyboard Shortcuts kept its menu accelerator while the text field has focus: &{ID:app.shortcuts Label:K
- TestSnapshotText — snapshots_test.go:184: missing "In · bytes-back": [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Sho
- TestTableRowMenuIsInTheInspectorMenu — menu_test.go:333: the row's menu is empty
- TestTableRowMenuOpensFromADurationCell — menu_test.go:302: right-clicking Duration opened [], want the row menu

## Group 3 (21)

- TestAdvancedReplayCountsCompletedAndCanceledSends — replay_test.go:201: replay did not finish
- TestAdvancedReplayIntervalSpacesStarts — replay_test.go:322: replay did not finish
- TestAdvancedReplayRunsConcurrentlyAndSummarizesStatuses — replay_test.go:150: replay did not finish
- TestAutoSelectHeapStaysFlatAtTheLimit — steady_state_test.go:68: 500 arrivals: 34.8 MiB, 500 rows, 0 open documents
- TestBodyFindBadRegexShowsTheErrorAndNoMatches — body_find_test.go:252: invalid regex error is not inline: [Main window Hide sidebar Commands Search requests, traffic and commands Ct
- TestBodyFindCaseSensitiveNeedsFindFocus — body_find_test.go:144: find command find.match-case is unavailable while the bar is focused
- TestBodyFindOptionKeysPressOnce — body_find_test.go:118: press 1 did not flip match-case exactly once: got false, want true
- TestBodyFindSurvivesReformattedAnswer — body_find_test.go:185: typed query = "{\"\"a\": 1", want "\"a\": 1"
- TestCaptureSplitRowClickSelectsAndFocusesItsGroup — capture_split_test.go:407: row "3 500 POST" is not drawn
- TestCaptureSplitShowsDataRowsInBothGroups — capture_split_test.go:310: group 1 owns no visible, marked data row: {Role:0 Name: Value: Description: Placeholder: RoleDescription: Boun
- TestCodeMockEditorAndSavedRuleLifecycle — scripts_test.go:522: mock script editor = [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show righ
- TestCollectionRecordingUIReflectsRemoteScopeAndGuardsRunningForm — collection_recording_ui_test.go:72: disabled form shows stale local scope: {open:true reviewed:false collection:Local draft environment:Other host
- TestCollectionRecordingUIStartStopAndDismiss — collection_recording_ui_test.go:45: running counters not visible
- TestContextMenuOpensAtThePointerAndMarksItsRow — menu_position_test.go:34: the tree menu did not open: []
- TestGlobalSearchCommandsAreRegistered — global_search_test.go:303: typing after search.focus left the query "findmex", want the selected text replaced
- TestGlobalSearchOptionsChangeMatches — global_search_test.go:131: match case = 5, want 4
- TestHeaderGridCompletesNamesAndValues — httpdocs_test.go:70: header name completion did not open: {field: kind:0 header: open:false selected:0 start:0 caret:0 dismissed: p
- TestHeaderGridKeepsVariableCompletion — httpdocs_test.go:112: variable completion did not win over the header value: {field: kind:0 header: open:false selected:0 start:0 ca
- TestReplayDialogSingleSendRestoresInspectNotification — replay_test.go:275: replay did not finish
- TestSplitRightAndCloseGroupCommands — capture_split_test.go:259: Split Right stayed enabled with two groups
- TestUIScreensUseTheCatalog — i18n_test.go:136: not a catalog message: protobuf_ui.go: "Message %d"

## Group 4 (3)

- TestChosenScriptRowUsesSelectionWash — selection_test.go:47: dark=false: only 0 pixels of the chosen row use the {230 234 229 255 0 true [0 0 0]} wash
- TestDeletingAFolderRemovesItsTreeOnly — delete_test.go:37: ui: no element labeled "Delete “Shop/Orders”…" among ["Main window" "Hide sidebar" "Commands" "Search requests
- TestRequestCookiesViewShowsCapturedCookieHeader — cookies_persistence_test.go:775: the collapsed request menu lacks Cookies 2: []

## Group 5 (27)

- TestACapturedRequestIsEditedInPlaceAndDiscardedBackToTheCapture — scenarios_ui_test.go:120: discarding edits did not reopen the capture as it was
- TestAutoGeneratedHeadersRespectUserHeadersAndCount — auto_headers_test.go:89: the chip does not count the remaining generated rows: [Main window Hide sidebar Commands Search requests, traf
- TestBodyMenuCopiesJSONAtCaret — json_breadcrumbs_test.go:314: ui: no element labeled "Copy JSONPath" among ["JSON path" "$" "Sibling keys and indices: $" "▾" "›" "data" "Si
- TestBreadcrumbBarSegmentsAndClipboard — json_breadcrumbs_test.go:53: bar = "$"
- TestBreadcrumbSegmentsMoveTheCaret — panic: runtime error: index out of range [1] with length 1 [recovered, repanicked]
- TestBreadcrumbSiblingMenuJumps — panic: runtime error: index out of range [-1] [recovered, repanicked]
- TestBreakpointModalKeysResolveThePause — https_test.go:183: the pause was not resolved
- TestComposeTemplateFillsAnEmptyDraftAndIsGoneOnceDirty — rules_compose_raw_test.go:137: Start from stayed on a dirty draft: ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and com
- TestNetworkModalEditsAndConfirmsDeletionAt960 — network_test.go:343: ui: no element labeled "Custom preset" among ["Custom network presets" "Custom network presets" "HTTP, inspect
- TestNetworkRuleEditorCopiesConditionsAndPersists — network_test.go:439: preset values were not copied: &{Name:Rule DownPerSec:0 UpPerSec:0 Latency:0s FailurePercent:0}
- TestProtobufInspectorLoadsSchemaAndSelectsMessages — protobuf_test.go:365: missing "2 of 2 messages": [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Sho
- TestQuickFixShortcutOnAndOffAVariable — quickfix_test.go:301: Cmd+. did not open fixes on the variable
- TestRawJoinsThePaneRowsOnlyWithRoom — rules_compose_raw_test.go:214: the wide response row has no More menu: ui: no element labeled "Response pane options" takes a click at its mi
- TestRequestConsoleAndRunsAreVisibleWithoutReexecution — panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
- TestResponseCheckHintDismissalLastsForTheSession — polish_response_ui_test.go:259: the hint stayed after it was dismissed
- TestRulesFilterHidesNonMatchingRows — rules_compose_raw_test.go:34: rules did not list before filtering: ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and co
- TestRulesMultiSelectDisablesEveryChosenRule — rules_compose_raw_test.go:79: ui: no element labeled "Rule 1: Alpha" among ["Main window" "Hide sidebar" "Commands" "Search requests, traffi
- TestSaveResponseMenuDisablesExampleForUnsavedDraft — polish_response_ui_test.go:70: saved request: Save as example = {Role:40 Name:Save as example Value: Description:Save as example · Save the r
- TestSavedCaptureFilterWriteFailureIsVisible — capture_views_test.go:531: a failed write was not reported: "Could not save filters: open /tmp/TestSavedCaptureFilterWriteFailureIsVisibl
- TestSavedCaptureFiltersSurviveRestart — capture_views_test.go:447: saving did not report what it did: [Views New view Capture view: Failing calls Failing calls Quick filter: Fai
- TestSavedSendOffersAddCheckHint — polish_response_ui_test.go:228: Add check left the focus outside the new check's Expected status: [Main window Hide sidebar Commands Search re
- TestScenarioRulesUIControlsSavedAndRunningConfiguration — scenarios_ui_test.go:312: the test did not number the global rule alone: ["Main window" "Hide sidebar" "Commands" "Search requests, traf
- TestSendFailureOffersCertificateAllowThenSendAgain — send_failure_ui_test.go:39: Send again missing after allowing: [Main window Hide sidebar Commands Search requests, traffic and commands Ct
- TestVariableCompletionInHeaderAndAuthFields — variables_test.go:543: no header completion: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show rig
- TestViewsAreNamedByWhatTheyShowAndCanBeRenamed — capture_views_test.go:835: ui: no element labeled "Filter name" among ["Views" "New view" "Capture view: api.example.com · 4xx" "api.exam
- TestWebSocketMessageProtobufViews — ws_session_test.go:68: ui: no element labeled "Session message 1" among ["Main window" "Hide sidebar" "Commands" "Search requests, tr
- TestWebSocketSessionKeepsConnectionAndRecordsPeerClose — ws_session_test.go:302: ui: no element labeled "Session message 210" among ["Main window" "Hide sidebar" "Commands" "Search requests, 

## Group 6 (15)

- TestEnvironmentDeleteConfirmationClosesAndUndoes — drop_import_undo_test.go:134: the confirmation stayed open after Delete
- TestImagePreviewRefusesHugeDeclaredCanvas — image_preview_test.go:152: ui: no element labeled "Show as text" takes a click at its middle: another or a scroll bar covers it, it has n
- TestMQTTConnectionFormUsesTypedNumbers — mqtt_test.go:418: typed keep-alive saved 60
- TestMQTTEmptyClientIDStaysClean — mqtt_test.go:392: opening a saved MQTT document marked it dirty
- TestMRUQuickSwitchCommitsPickOnEdit — editor_history_test.go:366: the test did not edit the picked tab
- TestMRUQuickSwitchWalksUntilTheChordEnds — editor_history_test.go:340: the quick-switch pick was not committed on Ctrl release
- TestMoreClickAreaFillsTheHeader — request_more_test.go:28: a click at the header's edge did not open More: []
- TestMoreOpensOnTheFirstClickAfterOpeningARequest — request_more_test.go:46: ui: no element labeled "More" takes a click at its middle: another or a scroll bar covers it, it has no size, 
- TestOutlineClickRevealAndFollowCursor — outline_test.go:274: outline section did not render: [Body text Divider Outline Hide Outline omegaOnly omegaOnly {1} other other 2]
- TestOutlineNarrowLayout — outline_test.go:447: the truncated label has no tooltip with its full text
- TestOutlineNarrowThreshold — outline_test.go:550: ui: no element labeled "Outline" takes a click at its middle: another or a scroll bar covers it, it has no siz
- TestResponseTabsFitTheirStrip — capture_inspector_layout_test.go:187: 1280 wide: the response row shows ["Body" "Headers" "Cookies"], want ["Body" "Headers" "Cookies" "Timing"], or
- TestScreensCallUikitNotMyGoWidgets — uikit_guard_test.go:85: requests.go:652: ui.TextInput bypasses uikit; use uikit.Input or uikit.SearchField, or put // Bare: <reason> o
- TestTabContextMenuClosesOthers — editor_history_test.go:131: tab menu lacks "Close": []
- TestUnicodeSendWarnsOnceAndStillSends — unicode_integration_test.go:110: Open field did not focus the URL: ["Main window" "Hide sidebar" "Commands" "Search requests, traffic and comma

## Group 7 (14)

- TestCollectionWizardCreatesReusableRequestsWithoutLeakingCredentials — collection_wizard_test.go:70: created 7 requests, open=true problem=
- TestDeleteActionIsLastInTheRowMenuAndUsesTheShortcut — flow_delete_test.go:119: last row-menu item = "", want Delete; menu []
- TestEnvQuickLookEditsCurrentInline — env_quicklook_test.go:77: the inline edit resolves as "https://initial.example"
- TestHeaderMenuAddsATrafficHeaderColumnAndHidesIt — columns_test.go:40: the added column is not in the table: [Main window Hide sidebar Commands Search requests, traffic and commands
- TestHeaderMenuAddsOptionalColumns — columns_test.go:205: the latency column is not in the table: [Main window Hide sidebar Commands Search requests, traffic and comman
- TestHeaderMenuReadsABodyColumnShownAgain — columns_test.go:124: the column shown again has no value: [Main window Hide sidebar Commands Search requests, traffic and commands 
- TestHeaderMenuResetRestoresTheDefaultTable — columns_test.go:96: the reset did not restore the default column order: # at 222, Status at 0, Method at 270
- TestMessagesPaneShowsTheWholeChosenMessage — messages_test.go:217: message search did not report a match
- TestMessagesPauseSurvivesLiveWindowEviction — messages_test.go:347: paused view changed while capture continued: ["Main window" "Hide sidebar" "Commands" "Search requests, traffi
- TestNavigationCommandsFollowTheStack — navigation_test.go:237: Go Forward stayed disabled with a forward stop
- TestRequestBodyFormatKeepsJSONC — jsonc_body_ui_test.go:31: ui: no element labeled "Request pane: Body" takes a click at its middle: another or a scroll bar covers it, it
- TestRerunFailedRequestsKeepsDataRowAndStartingVariables — panic: runtime error: index out of range [0] with length 0 [recovered, repanicked]
- TestRerunFailedRequestsOnlyRunsFailures — panic: runtime error: index out of range [0] with length 0 [recovered, repanicked]
- TestSwitchingConflictFilesShowsTheSelectedVersionsInsteadOfKeepingTheFirst — save_conflict_test.go:368: the second file's disk text is not shown: "{\"version\":1,\n  \"id\": \"a\",\n  \"name\": \"A\",\n  \"method\"

## Group 8 (5)

- TestBodyViewReadsTheDraftAsAFormOrProtobuf — inspector_tools_test.go:367: reading the draft as Protobuf changed it or showed nothing: ["Main window" "Hide sidebar" "Commands" "Search r
- TestCollectionTreeExpandsExamples — examples_test.go:283: Left did not collapse the examples
- TestInspectorCookiesPreserveScopeAndMaskValues — inspector_tools_test.go:128: ui: no element labeled "Reveal cookie values" takes a click at its middle: another or a scroll bar covers it, 
- TestInspectorStructuredErrorsRemainVisibleAndResetOnNewFlow — inspector_tools_test.go:466: ui: no element labeled "Response body format" takes a click at its middle: another or a scroll bar covers it, 
- TestSocketIODocumentEmitACKScopeAndPersistence — socketio_test.go:98: Socket.IO did not settle: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show
