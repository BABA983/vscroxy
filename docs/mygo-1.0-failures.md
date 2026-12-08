# MyGo 1.0 port: failing internal/app tests

Failures on MyGo v1.0.0-beta.6: all of internal/app runs in one process in about 3.5 minutes; these five fail, each on a MyGo gap the BABA983/mygo fork is fixing. Delete this file with docs/mygo-1.0-port.md once the port is done.

## Group 1 (5)

- TestAPIWorkflowPreservesIndependentContracts — panics in MyGo beta.6 (editor Context.Post); passes on egoist/mygo main from 83bf0c28, which no tag includes yet
- TestCaptureStartsBelowThreeBars — ui_test.go:2786: the table's head is not 24 high: {222 105 48 32}
- TestJSONExpansionSurvivesIncomingTraffic — ui_test.go:2396: Space did not collapse the focused JSON node
- TestMethodMenuTypesACustomMethod — ui_test.go:5172: no method field in the menu: [Main window Hide sidebar Commands Search requests, traffic and commands Ctrl K Show right sidebar Stack
- TestQueryAutocompleteCompletesKeysAndValuesWithoutTakingEnterOrDown — ui_test.go:7370: key completion: query "status:"

## Group 2 (0)

## Group 3 (0)


## Group 4 (0)


## Group 5 (0)


## Group 6 (0)


## Group 7 (0)


## Group 8 (0)
