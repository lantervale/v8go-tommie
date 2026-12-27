#include "plain_function.h"

#include <stdlib.h>
#include <string.h>

#include "_cgo_export.h"

#include "deps/include/v8-context.h"
#include "deps/include/v8-function.h"
#include "deps/include/v8-json.h"
#include "function_template.h"
#include "isolate-macros.h"

using namespace v8;

namespace {

// PlainArguments writes arguments one after the other: a byte that says
// its kind, then the 8 bytes of a number, or the 4 of a string's length
// and the string in UTF-8.
class PlainArguments {
 public:
  explicit PlainArguments(Isolate* iso) : iso_(iso) {}
  ~PlainArguments() {
    if (data_ != room_) {
      free(data_);
    }
  }

  PlainArguments(const PlainArguments&) = delete;
  PlainArguments& operator=(const PlainArguments&) = delete;

  // Add writes arg, or reports that it is not a plain value.
  bool Add(Local<Value> arg) {
    if (arg->IsString()) {
      return AddString(arg.As<String>());
    }
    if (arg->IsNumber()) {
      double number = arg.As<Number>()->Value();
      AddKind(PLAIN_NUMBER);
      Append(&number, sizeof(number));
      return true;
    }
    if (arg->IsNullOrUndefined()) {
      AddKind(PLAIN_NULL);
      return true;
    }
    if (arg->IsBoolean()) {
      AddKind(arg.As<Boolean>()->Value() ? PLAIN_TRUE : PLAIN_FALSE);
      return true;
    }
    return false;
  }

  char* data() { return data_; }
  size_t size() const { return size_; }

 private:
  bool AddString(Local<String> text) {
    size_t length = text->Utf8Length(iso_);
    if (length > UINT32_MAX) {
      return false;
    }
    uint32_t written = static_cast<uint32_t>(length);
    AddKind(PLAIN_STRING);
    Append(&written, sizeof(written));
    Reserve(length);
    text->WriteUtf8(iso_, data_ + size_, length,
                    String::WriteFlags::kReplaceInvalidUtf8);
    size_ += length;
    return true;
  }

  void AddKind(char kind) { Append(&kind, 1); }

  void Append(const void* bytes, size_t length) {
    Reserve(length);
    memcpy(data_ + size_, bytes, length);
    size_ += length;
  }

  void Reserve(size_t more) {
    size_t needed = size_ + more;
    if (needed <= capacity_) {
      return;
    }
    size_t capacity = capacity_ * 2 > needed ? capacity_ * 2 : needed;
    char* grown = static_cast<char*>(malloc(capacity));
    memcpy(grown, data_, size_);
    if (data_ != room_) {
      free(data_);
    }
    data_ = grown;
    capacity_ = capacity;
  }

  Isolate* iso_;
  char room_[512];
  char* data_ = room_;
  size_t size_ = 0;
  size_t capacity_ = sizeof(room_);
};

void PlainFunctionCallback(const FunctionCallbackInfo<Value>& info) {
  Isolate* iso = info.GetIsolate();
  HandleScope handle_scope(iso);

  PlainArguments args(iso);
  for (int i = 0; i < info.Length(); ++i) {
    if (!args.Add(info[i])) {
      FunctionTemplateCallback(info);
      return;
    }
  }

  int ctx_ref = iso->GetCurrentContext()
                    ->GetEmbedderDataV2(ContextDataIndex::REF)
                    .As<Integer>()
                    ->Value();
  int callback_ref = info.DataV2().As<Integer>()->Value();

  PlainAnswer answer;
  answer.kind = PLAIN_NULL;
  answer.text = nullptr;
  goPlainFunctionCallback(ctx_ref, callback_ref, args.data(), args.size(),
                          &answer);

  ReturnValue<Value> returned = info.GetReturnValue();
  switch (answer.kind) {
    case PLAIN_NULL:
      returned.SetNull();
      break;
    case PLAIN_TRUE:
    case PLAIN_FALSE:
      returned.Set(answer.kind == PLAIN_TRUE);
      break;
    case PLAIN_NUMBER:
      returned.Set(answer.number);
      break;
    case PLAIN_STRING:
    case PLAIN_JSON: {
      const char* text = answer.text ? answer.text : answer.room;
      Local<String> made;
      if (String::NewFromUtf8(iso, text, NewStringType::kNormal,
                              static_cast<int>(answer.length))
              .ToLocal(&made)) {
        Local<Value> parsed = made;
        if (answer.kind == PLAIN_STRING ||
            JSON::Parse(iso->GetCurrentContext(), made).ToLocal(&parsed)) {
          returned.Set(parsed);
        }
      }
      free(answer.text);
      break;
    }
    case PLAIN_VALUE:
      returned.Set(answer.value->ptr.Get(iso));
      break;
    case PLAIN_ERROR:
      iso->ThrowException(answer.value->ptr.Get(iso));
      break;
  }
}

}  // namespace

TemplatePtr NewPlainFunctionTemplate(IsolatePtr iso, int callback_ref) {
  Locker locker(iso);
  Isolate::Scope isolate_scope(iso);
  HandleScope handle_scope(iso);

  m_template* made = new m_template;
  made->iso = iso;
  made->ptr.Reset(iso, FunctionTemplate::New(iso, PlainFunctionCallback,
                                             Integer::New(iso, callback_ref)));
  return made;
}
