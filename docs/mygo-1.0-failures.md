# MyGo 1.0 port: failing internal/app tests

Failures on MyGo v1.0.0-beta.8: all of internal/app runs in one process in about 3.5 minutes; this one fails on a MyGo gap the BABA983/mygo fork is fixing. Delete this file with docs/mygo-1.0-port.md once the port is done.

## Group 1 (1)

- TestQueryAutocompleteCompletesKeysAndValuesWithoutTakingEnterOrDown — ui_test.go:7371: key completion: query "status:" — beta.8 has no combobox pick-continues change

## Group 2 (0)

## Group 3 (0)


## Group 4 (0)


## Group 5 (0)


## Group 6 (0)


## Group 7 (0)


## Group 8 (0)

## Not a MyGo gap

TestSettingsIndexBuildsOncePerLanguageAndChange is flaky on both beta.6 and beta.8 (9 failures in 40 runs on beta.6, 5 in 40 on beta.8, run alone): a settings generation change lands after the index's first build, so the test counts two builds across its 12 frames. It is unrelated to the bump.
