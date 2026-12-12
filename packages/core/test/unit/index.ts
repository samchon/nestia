import { test } from "node:test";

import { test_descriptor_capabilities } from "./test_descriptor_capabilities";
import { test_exception_manager_order } from "./test_exception_manager_order";
import { test_typia_version_guard } from "./test_typia_version_guard";

test("test_descriptor_capabilities", test_descriptor_capabilities);
test("test_exception_manager_order", test_exception_manager_order);
test("test_typia_version_guard", test_typia_version_guard);
