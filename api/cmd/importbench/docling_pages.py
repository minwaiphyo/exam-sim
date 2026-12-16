"""Export private benchmark artifacts from the optional Docling experiment."""

import json
import sys
import time
from contextlib import redirect_stdout
from pathlib import Path

from docling.datamodel.accelerator_options import AcceleratorDevice, AcceleratorOptions
from docling.datamodel.base_models import ConversionStatus, InputFormat
from docling.datamodel.pipeline_options import OcrMode, PdfPipelineOptions, RapidOcrOptions
from docling.document_converter import DocumentConverter, PdfFormatOption


def export(pdf: Path) -> dict:
    started = time.monotonic()
    options = PdfPipelineOptions(
        do_ocr=True,
        generate_parsed_pages=True,
        ocr_options=RapidOcrOptions(
            backend="onnxruntime", lang=["iso:en"], mode=OcrMode.FULL_PAGE
        ),
        accelerator_options=AcceleratorOptions(
            device=AcceleratorDevice.CPU, num_threads=2
        ),
        do_table_structure=False,
    )
    converter = DocumentConverter(
        allowed_formats=[InputFormat.PDF],
        format_options={InputFormat.PDF: PdfFormatOption(pipeline_options=options)},
    )
    result = converter.convert(pdf)
    if result.status != ConversionStatus.SUCCESS:
        raise RuntimeError(f"Docling conversion ended with status {result.status.value}")
    if any(page.size is None for page in result.pages):
        raise RuntimeError("Docling did not return all page dimensions")
    if not any(cell.from_ocr for page in result.pages for cell in page.cells):
        raise RuntimeError("Docling did not retain any OCR line geometry")
    document = result.document
    return {
        "Pages": [
            {
                "Number": index,
                "Width": page.size.width,
                "Height": page.size.height,
                "Lines": [
                    {
                        "Text": cell.text,
                        "Score": cell.confidence,
                        "Box": box_dict(
                            cell.rect.to_bounding_box().to_top_left_origin(page.size.height)
                        ),
                    }
                    for cell in page.cells
                    if cell.from_ocr and cell.text.strip()
                ],
            }
            for index, page in enumerate(result.pages, start=1)
        ],
        "TextPages": [
            document.export_to_text(page_no=number)
            for number in sorted(document.pages)
        ],
        "EngineSeconds": time.monotonic() - started,
    }


def box_dict(box) -> dict:
    return {"Left": box.l, "Top": box.t, "Right": box.r, "Bottom": box.b}


if __name__ == "__main__":
    with redirect_stdout(sys.stderr):
        artifact = export(Path(sys.argv[1]))
    json.dump(artifact, sys.stdout, allow_nan=False)
