import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import acctest_required as required


class RequiredAcceptanceTest(unittest.TestCase):
    def test_inventory_partitions_into_groups(self):
        expected = {(suite, test) for suite, tests in required.required_tests().items() for test in tests}
        selected = [test for group in range(10) for test in required.expected_tests(group)]
        self.assertCountEqual(expected, selected)

    def test_required_skips_are_removed_but_optional_hardware_is_retained(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / 'environment'
            with patch.object(required, 'required_tests', return_value={'suite': ['TestRequired']}):
                required.prepare_environment(json.dumps({'TestRequired': 'old issue', 'TestAccSocketWebUiPasswordRotation': 'hardware'}), output)
            actual = json.loads(output.read_text().split('=', 1)[1])
            self.assertEqual(actual, {'TestAccSocketWebUiPasswordRotation': 'hardware'})

    def test_missing_skipped_failed_or_partially_skipped_tests_fail_the_gate(self):
        for actions, success in [([], False), ([('TestRequired', 'skip')], False),
                                 ([('TestRequired', 'fail')], False),
                                 ([('TestRequired/child', 'skip'), ('TestRequired', 'pass')], False),
                                 ([('TestRequired', 'pass')], True)]:
            with self.subTest(actions=actions), tempfile.TemporaryDirectory() as directory:
                events = [json.dumps({'Package': 'example/suite', 'Test': test, 'Action': action}) for test, action in actions]
                (Path(directory) / '001-suite').write_text('\n'.join(events))
                if success:
                    required.check_results(directory, {('suite', 'TestRequired')})
                else:
                    with self.assertRaises(ValueError):
                        required.check_results(directory, {('suite', 'TestRequired')})
