#!/usr/bin/env python3
"""Require release-related acceptance cases to execute, not merely compile."""

import argparse
import json
import os
from pathlib import Path
import re

import acctest_groups as groups

INVENTORY = Path(__file__).with_name('acctest_required.json')

# Explicit CI exceptions. Keep local acceptance runs available for verifying fixes.
# Remove each exception and restore its required-inventory entry when unblocked.
STA_BLOCKED_TESTS = {
    'TestAccInternetFw_IDName': (
        'STA: ENG-184283 rejects mixed ID/name user references with ruleHasInvalidEntity; '
        're-enable after the backend fix is deployed.'),
    'TestAccLfSubPolicy': (
        'STA CI pool: LAN sub-policy creation is role-restricted; LAN_FW_PPS_RBAC rollout '
        'and main/sub-policy edit permissions are required. Re-enable after pool setup is corrected.'),
}


def required_tests():
    required = json.loads(INVENTORY.read_text())
    for suite, tests in required.items():
        if not re.fullmatch(r'[a-z0-9_]+', suite) or not tests:
            raise ValueError('Invalid required acceptance suite')
        source = '\n'.join(p.read_text() for p in (groups.ROOT / 'internal/acctests' / suite).glob('*_test.go'))
        declared = set(re.findall(r'^func (Test\w+)\(t \*testing\.T\)', source, re.MULTILINE))
        if len(tests) != len(set(tests)) or not set(tests) <= declared:
            raise ValueError(f'Unknown or duplicate required test in {suite}')
    return required


def prepare_environment(skip_json, output):
    skips = json.loads(skip_json or '{}')
    if not isinstance(skips, dict) or any(not isinstance(k, str) or not isinstance(v, str) for k, v in skips.items()):
        raise ValueError('TFACC_TEST_SKIP must be a JSON object of test names and reasons')
    required = {test for tests in required_tests().values() for test in tests}
    removed = sorted(required.intersection(skips))
    for test in removed:
        del skips[test]
    skips.update(STA_BLOCKED_TESTS)
    with Path(output).open('a') as stream:
        stream.write('TFACC_TEST_SKIP=' + json.dumps(skips, separators=(',', ':')) + '\n')
    for test, reason in STA_BLOCKED_TESTS.items():
        print(f'Skipping STA-blocked acceptance: {test}: {reason}')
    if removed:
        print('Running required tests despite obsolete skip settings: ' + ', '.join(removed))


def expected_tests(group):
    required = required_tests()
    selected = set()
    for unit in groups.plan()[group]['units']:
        for test in required.get(unit['suite'], []):
            if unit['test'] is None or unit['test'] == test:
                selected.add((unit['suite'], test))
    return selected


def check_results(directory, expected):
    outcomes, skipped = {}, set()
    for path in Path(directory).iterdir():
        if not path.is_file():
            continue
        for line in path.read_text(errors='replace').splitlines():
            try:
                event = json.loads(line)
            except json.JSONDecodeError:
                continue  # Compiler diagnostics are not JSON; the runner checks exit codes.
            if not isinstance(event, dict) or not isinstance(event.get('Test'), str):
                continue
            action = event.get('Action')
            if action not in {'pass', 'fail', 'skip'}:
                continue
            suite = event.get('Package', '').rsplit('/', 1)[-1]
            parent = event['Test'].split('/', 1)[0]
            key = (suite, parent)
            if key not in expected:
                continue
            if action == 'skip':
                skipped.add(key)
            if parent == event['Test']:
                outcomes[key] = action
    failures = []
    for suite, test in sorted(expected):
        key = suite, test
        status = 'skip' if key in skipped else outcomes.get(key, 'missing')
        print(f'Required acceptance: {suite}/{test}: {status}')
        if status != 'pass':
            failures.append(f'{suite}/{test}: {status}')
    if failures:
        raise ValueError('Required acceptance tests did not execute successfully: ' + '; '.join(failures))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('command', choices=['prepare', 'check'])
    parser.add_argument('--group', type=int, choices=range(groups.GROUP_COUNT))
    parser.add_argument('--directory', type=Path)
    args = parser.parse_args()
    if args.command == 'prepare':
        prepare_environment(os.environ.get('TFACC_TEST_SKIP', ''), os.environ['GITHUB_ENV'])
    else:
        if args.group is None or args.directory is None:
            parser.error('check requires --group and --directory')
        check_results(args.directory, expected_tests(args.group))


if __name__ == '__main__':
    try:
        main()
    except ValueError as error:
        raise SystemExit(str(error)) from None
