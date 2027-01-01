#include "context.h"
#include "_cgo_export.h"
#include "deps/include/v8-template.h"

#include "context-macros.h"
#include "module.h"
#include "template.h"
#include "unbound_script.h"
#include "value.h"

using namespace v8;

ContextPtr NewContext(IsolatePtr iso,
                      TemplatePtr global_template_ptr,
                      int ref) {
  Locker locker(iso);
  Isolate::Scope isolate_scope(iso);
  HandleScope handle_scope(iso);

  Local<ObjectTemplate> global_template;
  if (global_template_ptr != nullptr) {
    global_template = global_template_ptr->ptr.Get(iso).As<ObjectTemplate>();
  } else {
    global_template = ObjectTemplate::New(iso);
  }

  // For function callbacks we need a reference to the context, but because of
  // the complexities of C -> Go function pointers, we store a reference to the
  // context as a simple integer identifier; this can then be used on the Go
  // side to lookup the context in the context registry. We use slot 1 as slot 0
  // has special meaning for the Chrome debugger.
  //
  // SetEmbedderDataV3 doesn't grow the embedder data array, unlike V2.
  static_assert(ContextDataIndex::REF < V8_EMBEDDER_DATA_ARRAY_SIZE);
  static_assert(ContextDataIndex::WASM < V8_EMBEDDER_DATA_ARRAY_SIZE);
  static_assert(ContextDataIndex::NEXT < V8_EMBEDDER_DATA_ARRAY_SIZE);
  Local<Context> local_ctx = Context::New(iso, nullptr, global_template);
  local_ctx->SetEmbedderDataV3(ContextDataIndex::REF, Integer::New(iso, ref));
  local_ctx->SetEmbedderDataV3(ContextDataIndex::WASM, True(iso));
  local_ctx->SetEmbedderDataV3(ContextDataIndex::NEXT, False(iso));

  m_ctx* ctx = new m_ctx;
  ctx->ptr.Reset(iso, local_ctx);
  ctx->iso = iso;
  return ctx;
}

void ContextFree(ContextPtr ctx) {
  if (ctx == nullptr) {
    return;
  }
  ctx->ptr.Reset();

  for (auto it = ctx->vals.begin(); it != ctx->vals.end(); ++it) {
    auto value = it->second;
    value->ptr.Reset();
    if (value->go_handle != 0) {
      goDeleteHandle(value->go_handle);
    }
    delete value;
  }
  ctx->vals.clear();

  for (m_unboundScript* us : ctx->unboundScripts) {
    us->ptr.Reset();
    delete us;
  }

  for (auto& it : ctx->modules) {
    it.second->ptr.Reset();
    delete it.second;
  }

  delete ctx;
}

m_value* track_value(m_ctx* ctx, Local<Value> value) {
  m_value* val = new m_value;
  val->id = 0;
  val->iso = ctx->iso;
  val->ctx = ctx;
  val->ptr = Global<Value>(ctx->iso, value);
  return tracked_value(ctx, val);
}

m_value* tracked_value(m_ctx* ctx, m_value* val) {
  // (rogchap) we track values against a context so that when the context is
  // closed (either manually or GC'd by Go) we can also release all the
  // values associated with the context;
  if (val->id == 0) {
    val->id = ++ctx->nextValId;
    ctx->vals[val->id] = val;
  }

  return val;
}

ValuePtr ContextGlobal(ContextPtr ctx) {
  LOCAL_CONTEXT(ctx);
  m_value* val = new m_value;
  val->id = 0;

  val->iso = iso;
  val->ctx = ctx;
  val->ptr = Global<Value>(iso, local_ctx->Global());

  return tracked_value(ctx, val);
}

int ContextRetainedValueCount(ContextPtr ctx) {
  return ctx->vals.size();
}

RtnValue RunScript(ContextPtr ctx, const char* source, const char* origin) {
  LOCAL_CONTEXT(ctx);

  RtnValue rtn = {};

  MaybeLocal<String> maybeSrc =
      String::NewFromUtf8(iso, source, NewStringType::kNormal);
  MaybeLocal<String> maybeOgn =
      String::NewFromUtf8(iso, origin, NewStringType::kNormal);
  Local<String> src, ogn;
  if (!maybeSrc.ToLocal(&src) || !maybeOgn.ToLocal(&ogn)) {
    rtn.error = ExceptionError(try_catch, iso, local_ctx);
    return rtn;
  }

  ScriptOrigin script_origin(ogn);
  Local<Script> script;
  if (!Script::Compile(local_ctx, src, &script_origin).ToLocal(&script)) {
    rtn.error = ExceptionError(try_catch, iso, local_ctx);
    return rtn;
  }
  Local<Value> result;
  if (!script->Run(local_ctx).ToLocal(&result)) {
    rtn.error = ExceptionError(try_catch, iso, local_ctx);
    return rtn;
  }
  m_value* val = new m_value;
  val->id = 0;
  val->iso = iso;
  val->ctx = ctx;
  val->ptr = Global<Value>(iso, result);

  rtn.value = tracked_value(ctx, val);
  return rtn;
}

bool WasmCodeGenerationAllowed(Local<Context> context, Local<String> source) {
  // The isolate's internal context has no data of its own.
  if (context->GetNumberOfEmbedderDataFields() <= ContextDataIndex::WASM) {
    return true;
  }
  return !context->GetEmbedderDataV2(ContextDataIndex::WASM)
              .As<Value>()
              ->IsFalse();
}

void ContextAllowCodeGenerationFromStrings(ContextPtr ctx, int allow) {
  LOCAL_CONTEXT(ctx);
  local_ctx->AllowCodeGenerationFromStrings(allow != 0);
}

ModifyCodeGenerationFromStringsResult CodeGenerationFromStrings(
    Local<Context> context,
    Local<Value> source,
    bool is_code_like) {
  // What is no text is no code either: eval gives it back as it is.
  if (!source->IsString()) {
    return {true, {}};
  }
  // The isolate's internal context has no data of its own.
  if (context->GetNumberOfEmbedderDataFields() <= ContextDataIndex::NEXT ||
      !context->GetEmbedderDataV2(ContextDataIndex::NEXT)
           .As<Value>()
           ->IsTrue()) {
    return {false, {}};
  }
  context->SetEmbedderDataV3(ContextDataIndex::NEXT,
                             False(Isolate::GetCurrent()));
  return {true, {}};
}

void ContextAllowNextCodeGenerationFromStrings(ContextPtr ctx, int allow) {
  LOCAL_CONTEXT(ctx);
  local_ctx->SetEmbedderDataV3(ContextDataIndex::NEXT,
                               Boolean::New(iso, allow != 0));
}

void ContextAllowWasmCodeGeneration(ContextPtr ctx, int allow) {
  LOCAL_CONTEXT(ctx);
  local_ctx->SetEmbedderDataV3(ContextDataIndex::WASM,
                               Boolean::New(iso, allow != 0));
}

void ContextSetCodeGenerationErrors(ContextPtr ctx,
                                    const char* text,
                                    int text_len,
                                    const char* wasm,
                                    int wasm_len) {
  LOCAL_CONTEXT(ctx);
  Local<String> message;
  if (String::NewFromUtf8(iso, text, NewStringType::kNormal, text_len)
          .ToLocal(&message)) {
    local_ctx->SetErrorMessageForCodeGenerationFromStrings(message);
  }
  if (String::NewFromUtf8(iso, wasm, NewStringType::kNormal, wasm_len)
          .ToLocal(&message)) {
    local_ctx->SetErrorMessageForWasmCodeGeneration(message);
  }
}
