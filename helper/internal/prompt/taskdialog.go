package prompt

import "encoding/binary"

// taskDialogFields are the TASKDIALOGCONFIG fields the helper sets; the rest
// are zero.
type taskDialogFields struct {
	Flags         uint32
	Title         uintptr // PCWSTR
	Instruction   uintptr // PCWSTR
	Content       uintptr // PCWSTR, shown under the instruction
	Buttons       uintptr // *TASKDIALOG_BUTTON
	NButtons      uint32
	DefaultButton int32
	Callback      uintptr
}

// taskDialogConfig lays out a TASKDIALOGCONFIG for a pointer size of ptr
// bytes. commctrl.h declares it under #pragma pack(1), which Go structs can't
// express, so it is built byte by byte: 160 bytes on 64-bit, 96 on 32-bit.
// It is pure layout, so it is tested on any OS.
func taskDialogConfig(ptr int, f taskDialogFields) []byte {
	var b []byte
	u32 := func(v uint32) { b = binary.LittleEndian.AppendUint32(b, v) }
	p := func(v uintptr) {
		if ptr == 8 {
			b = binary.LittleEndian.AppendUint64(b, uint64(v))
		} else {
			b = binary.LittleEndian.AppendUint32(b, uint32(v))
		}
	}
	size := uint32(8*4 + 16*ptr)
	u32(size)                    // cbSize
	p(0)                         // hwndParent
	p(0)                         // hInstance
	u32(f.Flags)                 // dwFlags
	u32(0)                       // dwCommonButtons
	p(f.Title)                   // pszWindowTitle
	p(0)                         // hMainIcon / pszMainIcon
	p(f.Instruction)             // pszMainInstruction
	p(f.Content)                 // pszContent
	u32(f.NButtons)              // cButtons
	p(f.Buttons)                 // pButtons
	u32(uint32(f.DefaultButton)) // nDefaultButton
	u32(0)                       // cRadioButtons
	p(0)                         // pRadioButtons
	u32(0)                       // nDefaultRadioButton
	p(0)                         // pszVerificationText
	p(0)                         // pszExpandedInformation
	p(0)                         // pszExpandedControlText
	p(0)                         // pszCollapsedControlText
	p(0)                         // hFooterIcon / pszFooterIcon
	p(0)                         // pszFooter
	p(f.Callback)                // pfCallback
	p(0)                         // lpCallbackData
	u32(0)                       // cxWidth
	return b
}

// taskDialogButtons lays out packed TASKDIALOG_BUTTON {int id; PCWSTR text}.
func taskDialogButtons(ptr int, ids []int32, texts []uintptr) []byte {
	var b []byte
	for i, id := range ids {
		b = binary.LittleEndian.AppendUint32(b, uint32(id))
		if ptr == 8 {
			b = binary.LittleEndian.AppendUint64(b, uint64(texts[i]))
		} else {
			b = binary.LittleEndian.AppendUint32(b, uint32(texts[i]))
		}
	}
	return b
}
