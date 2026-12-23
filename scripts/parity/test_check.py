import unittest

from check import expand, fingerprint, verify


class ComparisonTest(unittest.TestCase):
    def test_nested_input_or_output_changes_fail(self):
        spec = {"defs": {"item": {"properties": {"field": {"type": "string"}}}}}
        data = {"items": {"$ref": "#/defs/item"}}
        before = fingerprint(expand(data, spec))
        del spec["defs"]["item"]["properties"]["field"]
        after = fingerprint(expand(data, spec))
        for name in ("input", "response"):
            with self.assertRaisesRegex(SystemExit, name):
                verify({"op": before}, {"op": after}, name)

    def test_removed_option_and_unmapped_operation_fail(self):
        for actual in ({"edit": []}, {}, {"edit": ["--resource-id"], "new": []}):
            with self.assertRaises(SystemExit):
                verify({"edit": ["--resource-id"]}, actual, "CLI")


if __name__ == "__main__":
    unittest.main()
