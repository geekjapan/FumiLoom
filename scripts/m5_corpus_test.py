"""Offline checks for the validation-only corpus downloader."""
import io
from pathlib import Path
import sys
import tempfile
import unittest
import urllib.error
import urllib.request

sys.dont_write_bytecode = True
import m5_corpus


class CorpusLimits(unittest.TestCase):
    def test_redirect_is_rejected_before_followup(self):
        handler = m5_corpus.NoRedirect()
        req = urllib.request.Request("https://www.aozora.gr.jp/cards/1/files/1.zip")
        with self.assertRaises(urllib.error.HTTPError):
            handler.redirect_request(req, None, 302, "Found", {}, "https://example.invalid/changed")

    def test_cached_archive_is_limited_before_hashing(self):
        work = {"id": 1, "work_rights": "なし", "contributors": [{"rights": "なし"}],
                "encoding": "ShiftJIS", "input_by": "試験", "proof_by": "試験"}
        with tempfile.TemporaryDirectory() as temp:
            cache = Path(temp)
            with (cache / "1.zip").open("wb") as f:
                f.truncate(m5_corpus.MAX_ARCHIVE + 1)
            with self.assertRaisesRegex(ValueError, "size limit"):
                m5_corpus.manuscript(work, cache, False)
        self.assertEqual(m5_corpus.bounded_read(io.BytesIO(b"book")), b"book")


if __name__ == "__main__":
    unittest.main()
