# MyGo 1.0 port: failing internal/app tests

Failures on MyGo v1.0.0-beta.6: 1521 pass, 6 fail (TestAutoSelectHeapStaysFlatAtTheLimit takes about 80 s and can exceed the 110 s per-test limit under the parallel run; it passes alone). Each test ran in its own process. Delete this file with docs/mygo-1.0-port.md once the port is done.

## Group 1 (5)

- TestAPIWorkflowPreservesIndependentContracts — panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
- TestCaptureStartsBelowThreeBars — ui_test.go:2786: the table's head is not 24 high: {222 105 48 32}
- TestJSONExpansionSurvivesIncomingTraffic — ui_test.go:2396: Space did not collapse the focused JSON node
- TestMethodMenuTypesACustomMethod — ui_test.go:5172: no method field in the menu: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar Stack
- TestQueryAutocompleteCompletesKeysAndValuesWithoutTakingEnterOrDown — ui_test.go:7370: key completion: query "status:"

## Group 2 (1)

- TestSnapshotText — panic: test timed out after 1m50s

## Group 3 (0)


## Group 4 (0)


## Group 5 (0)


## Group 6 (0)


## Group 7 (0)


## Group 8 (0)
