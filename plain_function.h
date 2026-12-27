#ifndef V8GO_PLAIN_FUNCTION_H
#define V8GO_PLAIN_FUNCTION_H

#include <stddef.h>

#include "template.h"
#include "value.h"

// The kinds of a plain value, as an argument is written and an answer is
// told.
enum {
  PLAIN_NULL = 0,
  PLAIN_TRUE = 1,
  PLAIN_FALSE = 2,
  PLAIN_NUMBER = 3,
  PLAIN_STRING = 4,
  PLAIN_VALUE = 5,
  PLAIN_ERROR = 6,
  PLAIN_JSON = 7,
};

#define PLAIN_ANSWER_ROOM 512

// PlainAnswer is what Go answers a plain call. A string is in room when
// it fits, else in text, which is malloc'ed and the callback's to free.
typedef struct {
  int kind;
  double number;
  ValuePtr value;
  size_t length;
  char* text;
  char room[PLAIN_ANSWER_ROOM];
} PlainAnswer;

#ifdef __cplusplus
extern "C" {
#endif

extern TemplatePtr NewPlainFunctionTemplate(IsolatePtr iso_ptr,
                                            int callback_ref);

#ifdef __cplusplus
}
#endif

#endif
