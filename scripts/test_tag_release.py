import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from scripts import tag_release


class TagReleaseTests(unittest.TestCase):
    def test_release_tags_share_version_and_start_with_api(self) -> None:
        self.assertEqual(
            tag_release.release_tags((0, 1, 19)),
            (
                "backend/api/v0.1.19",
                "backend/client/v0.1.19",
                "backend/v0.1.19",
                "v0.1.19",
                "npm/v0.1.19",
            ),
        )

    def test_final_release_tags_exclude_already_published_api(self) -> None:
        api_tag, *final_tags = tag_release.release_tags((0, 1, 19))
        with patch.object(tag_release, "tag_commit", side_effect={api_tag: "api-commit"}.get):
            self.assertEqual(tag_release.resolve_release_tags((0, 1, 19)), tuple(final_tags))

    def test_final_release_tags_resume_only_matching_tags(self) -> None:
        version = (0, 1, 19)
        _, client, backend, root, npm = tag_release.release_tags(version)
        with patch.object(tag_release, "tag_commit", side_effect={client: "head"}.get):
            self.assertEqual(tag_release.resolve_release_tags(version, "head"), (backend, root, npm))
            with self.assertRaisesRegex(RuntimeError, "拒绝覆盖"):
                tag_release.resolve_release_tags(version, "other")

    def test_ensure_api_tag_reuses_published_module_with_unchanged_contents(self) -> None:
        with (
            patch.object(tag_release, "tag_commit", return_value="api-commit"),
            patch.object(tag_release, "run", return_value="same-tree\nsame-tree") as run,
        ):
            tag_release.ensure_api_tag((0, 1, 19), "release-commit")

        run.assert_called_once_with(
            ["git", "rev-parse", "api-commit:backend/api", "release-commit:backend/api"]
        )

    def test_ensure_api_tag_rejects_published_module_with_changed_contents(self) -> None:
        with (
            patch.object(tag_release, "tag_commit", return_value="api-commit"),
            patch.object(tag_release, "run", return_value="old-tree\nnew-tree") as run,
            self.assertRaisesRegex(RuntimeError, "内容不同.*VERSION"),
        ):
            tag_release.ensure_api_tag((0, 1, 19), "release-commit")

        self.assertEqual(run.call_count, 1)

    def test_release_recovers_with_conflicting_local_tag_and_missing_root_tag(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            checkout = Path(directory) / "checkout"
            remote = Path(directory) / "origin.git"
            subprocess.run(["git", "init", "--quiet", "--bare", str(remote)], check=True)
            subprocess.run(["git", "init", "--quiet", "--initial-branch=main", str(checkout)], check=True)

            run = tag_release.run

            def git(*args: str) -> str:
                return run(["git", *args], cwd=checkout)

            git("config", "user.name", "Release test")
            git("config", "user.email", "release@example.invalid")
            git("config", "commit.gpgsign", "false")
            git("config", "fetch.pruneTags", "true")
            git("remote", "add", "origin", str(remote))
            git("commit", "--quiet", "--allow-empty", "-m", "Initial commit")
            base = git("rev-parse", "HEAD")
            git("push", "origin", "main", f"{base}:refs/tags/v0.1.18")
            git("commit", "--quiet", "--allow-empty", "-m", "chore(release): 发布 backend/api v0.1.19")
            api_head = git("rev-parse", "HEAD")
            git("commit", "--quiet", "--allow-empty", "-m", "chore(release): 统一升级 v0.1.19")
            head = git("rev-parse", "HEAD")
            git("tag", "v0.1.18", head)

            with patch.object(tag_release, "run", side_effect=lambda cmd, **kwargs: run(cmd, cwd=checkout, **kwargs)):
                tag_release.fetch_remote("main")
                self.assertEqual(tag_release.tag_commit("v0.1.18"), base)
                self.assertEqual(git("rev-parse", "refs/tags/v0.1.18"), head)
                self.assertEqual(tag_release.release_commit_at_head(api_head, base), ((0, 1, 19), "api"))
                self.assertEqual(tag_release.release_commit_at_head(head, base), ((0, 1, 19), "final"))
                with self.assertRaisesRegex(RuntimeError, "未与 origin 同步"):
                    tag_release.release_commit_at_head(base, head)

                git("push", "origin", "main", f"{head}:refs/tags/backend/client/v0.1.19")
                tag_release.fetch_remote("main")
                self.assertEqual(tag_release.release_commit_at_head(head, head), ((0, 1, 19), "final"))
                git("tag", "v0.1.19", base)
                tag_release.push_tag("v0.1.19", head)
                tag_release.fetch_remote("main")
                self.assertEqual(tag_release.tag_commit("v0.1.19"), head)
                self.assertEqual(git("rev-parse", "refs/tags/v0.1.19"), base)
                self.assertEqual(git("rev-parse", "refs/tags/v0.1.18"), head)

    def test_update_api_module_version_rewrites_dependency(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            go_mod = Path(directory) / "go.mod"
            go_mod.write_text(
                "module example.com/app\n\n"
                "require github.com/liujitcn/kratos-admin/backend/api v0.0.36\n",
                encoding="utf-8",
            )

            changed = tag_release.update_api_module_version(go_mod, (0, 1, 19))

            self.assertTrue(changed)
            self.assertIn(
                "github.com/liujitcn/kratos-admin/backend/api v0.1.19",
                go_mod.read_text(encoding="utf-8"),
            )


if __name__ == "__main__":
    unittest.main()
